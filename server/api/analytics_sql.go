package main

import (
	"strconv"
	"strings"
	"time"
)

// SQL for the analytics endpoints is assembled only from the fixed fragments
// in this file, whitelisted column names, and {name:Type} placeholders whose
// values travel as HTTP query parameters. Request strings never reach SQL text.

// contextColumns maps the public context filter keys to fixed path.events columns.
var contextColumns = map[string]string{
	"app_version":         "app_version",
	"os_name":             "os_name",
	"os_version":          "os_version",
	"device_model":        "device_model",
	"device_manufacturer": "device_manufacturer",
	"network_type":        "network_type",
	"locale":              "locale",
	"screen_name":         "screen_name",
	"sdk_version":         "sdk_version",
}

// contextKeys lists contextColumns in the order the property-keys picker returns them.
var contextKeys = []string{"app_version", "os_name", "os_version", "device_model", "device_manufacturer",
	"network_type", "locale", "screen_name", "sdk_version"}

const zeroUUID = "toUUID('00000000-0000-0000-0000-000000000000')"

// latestOverridesSQL keeps the newest canonical person for each merged person.
const latestOverridesSQL = `SELECT person_id, argMax(canonical_person_id, updated_at) AS canonical
	FROM path.person_overrides
	WHERE project_id = {project_id:UUID}
	GROUP BY person_id`

// sqlParams collects bound parameter values for one query.
type sqlParams struct {
	values map[string]string
	next   int
}

func newSQLParams(projectID string) *sqlParams {
	return &sqlParams{values: map[string]string{"project_id": projectID}}
}

// bind stores value under a fresh name and returns its placeholder.
func (p *sqlParams) bind(chType, value string) string {
	name := "p" + strconv.Itoa(p.next)
	p.next++
	return p.named(name, chType, value)
}

// named stores value under a fixed name, for parameters referenced more than once.
// Values are raw: the ClickHouse client escapes them when it sends the query.
func (p *sqlParams) named(name, chType, value string) string {
	p.values[name] = value
	return "{" + name + ":" + chType + "}"
}

// stringArray returns an Array(String) literal of one bound String parameter
// per value. ClickHouse would read a single Array(String) parameter as a
// quoted literal rather than in the escaped format the client sends, so the
// elements are bound one by one.
func (p *sqlParams) stringArray(values []string) string {
	elements := make([]string, len(values))
	for i, value := range values {
		elements[i] = p.bind("String", value)
	}
	return "CAST([" + strings.Join(elements, ", ") + "] AS Array(String))"
}

func chTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.000")
}

// valueExpr returns the SQL value of a filter or breakdown key on a path.events row.
// Event properties are string-valued (spec/schema/v1/event.json).
func (p *sqlParams) valueExpr(kind, key string) string {
	if kind == filterKindContext {
		return contextColumns[key]
	}
	return "JSONExtractString(properties, " + p.bind("String", key) + ")"
}

// presentExpr is true when a row has the key: a property that is present, or
// a context value that is not empty (the collector stores missing context as ”).
func (p *sqlParams) presentExpr(kind, key string) string {
	if kind == filterKindContext {
		return contextColumns[key] + " != ''"
	}
	return "JSONHas(properties, " + p.bind("String", key) + ")"
}

// breakdownColumns expose a breakdown key as bd_set (UInt8, 0 when the row
// lacks the key) and bd_val (the value, ” when unset). Keeping the two apart
// means no real value can collide with "not set" or "other values".
func (p *sqlParams) breakdownColumns(b *breakdown) []sourceColumn {
	return []sourceColumn{
		{"bd_set", "toUInt8(" + p.presentExpr(b.Kind, b.Key) + ")"},
		{"bd_val", p.valueExpr(b.Kind, b.Key)},
	}
}

func (p *sqlParams) filterSQL(f filter) string {
	if f.Op == opSet || f.Op == opNotSet {
		present := p.presentExpr(f.Kind, f.Key)
		if f.Op == opNotSet {
			return "NOT " + present
		}
		return present
	}
	value := p.valueExpr(f.Kind, f.Key)
	operand := p.bind("String", *f.Value)
	switch f.Op {
	case opEq:
		return value + " = " + operand
	case opNeq:
		return value + " != " + operand
	case opContains:
		return "positionCaseInsensitiveUTF8(" + value + ", " + operand + ") > 0"
	default: // opNotContains; validation rejects anything else.
		return "positionCaseInsensitiveUTF8(" + value + ", " + operand + ") = 0"
	}
}

// noFilters is the condition for an empty filter list.
const noFilters = "1"

// filtersSQL joins filters with AND, or returns noFilters when there are none.
func (p *sqlParams) filtersSQL(filters []filter) string {
	if len(filters) == 0 {
		return noFilters
	}
	parts := make([]string, len(filters))
	for i, f := range filters {
		parts[i] = "(" + p.filterSQL(f) + ")"
	}
	return strings.Join(parts, " AND ")
}

type sourceColumn struct {
	alias string
	expr  string
}

// resolvedEvents returns a subquery with one row per stored event in
// [from, to) that matches where, exposing ts, pid (the resolved person) and
// the extra columns. FINAL collapses retried copies of an event, which share
// the full sort key including event_id; the by_person projection is not used.
// Measured on 5M rows, FINAL stayed under the 512 MiB query cap where
// GROUP BY event_id and LIMIT 1 BY event_id did not.
func (p *sqlParams) resolvedEvents(from, to time.Time, where []string, extra []sourceColumn) string {
	var outer, inner strings.Builder
	outer.WriteString("SELECT d.ts AS ts, if(o.canonical = " + zeroUUID + ", d.raw_pid, o.canonical) AS pid")
	inner.WriteString("SELECT timestamp AS ts, person_id AS raw_pid")
	for _, c := range extra {
		outer.WriteString(", d." + c.alias + " AS " + c.alias)
		inner.WriteString(", " + c.expr + " AS " + c.alias)
	}
	inner.WriteString("\n\t\tFROM path.events FINAL\n\t\tWHERE project_id = {project_id:UUID}")
	inner.WriteString("\n\t\t\tAND timestamp >= " + p.bind("DateTime64(3, 'UTC')", chTime(from)))
	inner.WriteString("\n\t\t\tAND timestamp < " + p.bind("DateTime64(3, 'UTC')", chTime(to)))
	for _, condition := range where {
		if condition == noFilters {
			continue
		}
		inner.WriteString("\n\t\t\tAND " + condition)
	}
	outer.WriteString("\n\tFROM (" + inner.String() + ") AS d\n\tLEFT JOIN (" + latestOverridesSQL + ") AS o ON d.raw_pid = o.person_id")
	return outer.String()
}

// analyticsSettings apply to every analytics read on top of querySettings.
func analyticsSettings(maxRows int, maxBytes int64) map[string]string {
	settings := querySettings(maxRows, maxBytes)
	// Duplicates share a partition, so FINAL never needs to merge across them.
	settings["do_not_merge_across_partitions_select_final"] = "1"
	// Insights buckets are DateTime values printed as 2026-11-01T00:00:00Z.
	settings["date_time_output_format"] = "iso"
	return settings
}
