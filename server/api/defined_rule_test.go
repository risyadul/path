package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func mustRule(t *testing.T, raw string) definedRule {
	t.Helper()
	rule, err := parseRule(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("parseRule(%s): %v", raw, err)
	}
	return rule
}

func TestParseRuleAcceptsEveryFieldAndOp(t *testing.T) {
	for _, field := range ruleFieldNames {
		for _, op := range []string{ruleOpEq, ruleOpContains, ruleOpStartsWith, ruleOpEndsWith} {
			raw := `{"version":1,"match":"any","conditions":[{"field":"` + field + `","op":"` + op + `","value":"Pickup"}]}`
			mustRule(t, raw)
		}
	}
	rule := mustRule(t, `{"version":1,"match":"all","conditions":[
		{"field":"screen_name","op":"eq","value":"Home"},
		{"field":"element_selector","op":"matches_selector","value":"CardView#cvPickup"}]}`)
	if rule.selectors[1] == "" || len(rule.selectors) != 1 {
		t.Fatalf("selector not compiled: %+v", rule.selectors)
	}
}

func TestParseRuleRejects(t *testing.T) {
	long := strings.Repeat("a", maxRuleValueLength+1)
	tests := map[string]struct{ raw, want string }{
		"empty":             {``, "rule is required"},
		"null":              {`null`, "rule is required"},
		"array":             {`[]`, "JSON object"},
		"missing version":   {`{"match":"any","conditions":[{"field":"event","op":"eq","value":"a"}]}`, "rule.version must be 1"},
		"future version":    {`{"version":2,"match":"any","conditions":[{"field":"event","op":"eq","value":"a"}]}`, "rule.version must be 1"},
		"string version":    {`{"version":"1","match":"any","conditions":[]}`, "rule.version has the wrong type"},
		"unknown field":     {`{"version":1,"match":"any","conditions":[],"sql":"1"}`, `unknown field "sql"`},
		"unknown cond key":  {`{"version":1,"match":"any","conditions":[{"field":"event","op":"eq","value":"a","regex":"."}]}`, `unknown field "regex"`},
		"trailing data":     {`{"version":1,"match":"any","conditions":[{"field":"event","op":"eq","value":"a"}]} {}`, "single JSON object"},
		"bad match":         {`{"version":1,"match":"none","conditions":[{"field":"event","op":"eq","value":"a"}]}`, "rule.match must be any or all"},
		"no conditions":     {`{"version":1,"match":"any","conditions":[]}`, "rule.conditions must hold 1 to 20"},
		"too many":          {`{"version":1,"match":"any","conditions":[` + strings.Repeat(`{"field":"event","op":"eq","value":"a"},`, 20) + `{"field":"event","op":"eq","value":"a"}]}`, "1 to 20"},
		"unknown column":    {`{"version":1,"match":"any","conditions":[{"field":"properties","op":"eq","value":"a"}]}`, "rule.conditions[0].field must be one of"},
		"sql as field":      {`{"version":1,"match":"any","conditions":[{"field":"1) OR (1","op":"eq","value":"a"}]}`, "field must be one of"},
		"regex op":          {`{"version":1,"match":"any","conditions":[{"field":"event","op":"regex","value":"a.*"}]}`, "op must be one of"},
		"empty value":       {`{"version":1,"match":"any","conditions":[{"field":"event","op":"eq","value":""}]}`, "value must be 1 to 255"},
		"long value":        {`{"version":1,"match":"any","conditions":[{"field":"event","op":"eq","value":"` + long + `"}]}`, "value must be 1 to 255"},
		"control character": {`{"version":1,"match":"any","conditions":[{"field":"event","op":"eq","value":"a\u0000b"}]}`, "control characters"},
		"selector op elsewhere": {`{"version":1,"match":"any","conditions":[{"field":"screen_name","op":"matches_selector","value":"Home"}]}`,
			"only allowed for element_selector"},
		"raw regex selector": {`{"version":1,"match":"any","conditions":[{"field":"element_selector","op":"matches_selector","value":".*"}]}`,
			"not a valid selector"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := parseRule(json.RawMessage(tc.raw))
			var invalidRequest requestError
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error containing %q", err, tc.want)
			}
			if !asRequestError(err, &invalidRequest) {
				t.Fatalf("%v is not a request error", err)
			}
		})
	}
}

func asRequestError(err error, target *requestError) bool {
	e, ok := err.(requestError)
	if ok {
		*target = e
	}
	return ok
}

// TestCompileSelectorGolden pins the RE2 text for representative selectors.
// The patterns hold no backslashes: metacharacters in names are written as
// one-character classes, so no escaping layer can change them.
func TestCompileSelectorGolden(t *testing.T) {
	tests := []struct{ selector, want string }{
		{"CardView#cvPickup", ">CardView(?::eq[(][0-9]+[)])?#cvPickup$"},
		{"#cvPickup", ">[^>#]*(?::eq[(][0-9]+[)])?#cvPickup$"},
		{"Button:eq(2)", ">Button:eq[(]2[)](?:#[^>]*)?$"},
		{":eq(0)", ">[^>#]*:eq[(]0[)](?:#[^>]*)?$"},
		{"LinearLayout > CardView:eq(2)#cvPickup", ">LinearLayout(?::eq[(][0-9]+[)])?(?:#[^>]*)?>CardView:eq[(]2[)]#cvPickup$"},
		{"[root]>…>Button:eq(2)", "^[[]root[]](?:>[^>]*)*>Button:eq[(]2[)](?:#[^>]*)?$"},
		{"[root]>...>…>Button", "^[[]root[]](?:>[^>]*)*>Button(?::eq[(][0-9]+[)])?(?:#[^>]*)?$"},
		{"[root]>LinearLayout:eq(0)>CardView:eq(0)#demoPickup",
			"^[[]root[]]>LinearLayout:eq[(]0[)](?:#[^>]*)?>CardView:eq[(]0[)]#demoPickup$"},
		{"RecyclerView>…>#add_to.cart", ">RecyclerView(?::eq[(][0-9]+[)])?(?:#[^>]*)?(?:>[^>]*)*>[^>#]*(?::eq[(][0-9]+[)])?#add_to[.]cart$"},
		{"Compose:Button#pay", ">Compose:Button(?::eq[(][0-9]+[)])?#pay$"},
		{"$Proxy1.Inner-View", ">[$]Proxy1[.]Inner-View(?::eq[(][0-9]+[)])?(?:#[^>]*)?$"},
		{"Bütton#ok", ">Bütton(?::eq[(][0-9]+[)])?#ok$"},
	}
	for _, tc := range tests {
		got, err := compileSelector(tc.selector)
		if err != nil {
			t.Fatalf("compileSelector(%q): %v", tc.selector, err)
		}
		if got != tc.want {
			t.Errorf("compileSelector(%q)\n got %s\nwant %s", tc.selector, got, tc.want)
		}
		if strings.Contains(got, `\`) {
			t.Errorf("compileSelector(%q) produced a backslash: %s", tc.selector, got)
		}
		if _, err := regexp.Compile(got); err != nil {
			t.Errorf("compileSelector(%q) is not valid RE2: %v", tc.selector, err)
		}
	}
}

// TestSelectorMatching runs compiled patterns with Go's RE2 engine (the same
// syntax ClickHouse match() uses) against captured selectors.
func TestSelectorMatching(t *testing.T) {
	const (
		pickup    = "[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup"
		pickupAlt = "[root]>FrameLayout:eq(1)>LinearLayout:eq(0)>CardView:eq(0)#cvPickup"
		button    = "[root]>LinearLayout:eq(0)>RecyclerView:eq(1)#list>FrameLayout:eq(3)>Button:eq(2)"
		buttonNoE = "[root]>LinearLayout:eq(0)>Button:eq(2)"
		cut       = "…>RecyclerView:eq(1)#list>FrameLayout:eq(3)>Button:eq(2)#addToCart"
		compose   = "[root]>Compose:Column:eq(0)>Compose:Button:eq(1)#pay"
		bareIOS   = "[root]>UIView>UIButton#pay"
	)
	tests := []struct {
		selector, captured string
		want               bool
	}{
		// Suffix match on the target.
		{"CardView#cvPickup", pickup, true},
		{"CardView#cvPickup", pickupAlt, true},
		{"#cvPickup", pickup, true},
		{"CardView", pickup, true},
		{"CardView:eq(2)", pickup, true},
		{"CardView:eq(1)", pickup, false},
		{"CardView:eq(20)", pickup, false},
		{"Card", pickup, false},            // class prefix is not a match
		{"View#cvPickup", pickup, false},   // class suffix is not a match
		{"CardView#cvPick", pickup, false}, // entry prefix is not a match
		{"#Pickup", pickup, false},         // entry suffix is not a match
		{"LinearLayout", pickup, false},    // an ancestor is not the target
		{"CardView#cvPickup>Button", pickup, false},
		// Direct parents.
		{"LinearLayout>CardView#cvPickup", pickup, true},
		{"LinearLayout:eq(0)>CardView:eq(2)", pickup, true},
		{"FrameLayout>CardView#cvPickup", pickupAlt, false},
		{"FrameLayout>…>CardView#cvPickup", pickupAlt, true},
		{"FrameLayout>…>CardView#cvPickup", pickup, false},
		// Rooted patterns.
		{"[root]>…>Button:eq(2)", button, true},
		{"[root]>…>Button:eq(2)", buttonNoE, true},
		{"[root]>Button:eq(2)", buttonNoE, false},
		{"[root]>LinearLayout>Button", buttonNoE, true},
		{"[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup", pickup, true},
		{"[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup", pickupAlt, false},
		{"[root]>…>Button#addToCart", cut, false}, // the root of a cut selector is unknown
		{"RecyclerView>…>#addToCart", cut, true},
		{"#list>…>Button", button, true},
		{"#list>Button", button, false},
		// Wildcards match zero segments too.
		{"LinearLayout>…>CardView", pickup, true},
		{"…>CardView#cvPickup>…", pickup, true},
		// Compose classes contain ':'.
		{"Compose:Button#pay", compose, true},
		{"Compose:Button:eq(1)", compose, true},
		{"Compose#pay", compose, false},
		{"Button#pay", compose, false},
		// Segments without :eq(n).
		{"UIButton#pay", bareIOS, true},
		{"UIView>UIButton", bareIOS, true},
		{"UIButton:eq(0)", bareIOS, false},
	}
	for _, tc := range tests {
		pattern, err := compileSelector(tc.selector)
		if err != nil {
			t.Fatalf("compileSelector(%q): %v", tc.selector, err)
		}
		if got := regexp.MustCompile(pattern).MatchString(tc.captured); got != tc.want {
			t.Errorf("%q against %q = %v, want %v (pattern %s)", tc.selector, tc.captured, got, tc.want, pattern)
		}
	}
}

func TestCompileSelectorRejectsHostileInput(t *testing.T) {
	for _, selector := range []string{
		"",
		">",
		"A>>B",
		"[root]",
		"…",
		"[root]>…",
		"A>[root]>B",
		".*",
		"(a+)+$",
		"A|B",
		"A\\>B",
		"A B",
		"A*",
		"A#",
		"#",
		"A:eq()",
		"A:eq(-1)",
		"A:eq(01)",
		"A:eq(10001)",
		"A:eq(1",
		"A#b#c",
		"A#(?i)b",
		"A[0]",
		"A'); DROP TABLE path.events; --",
		"A\nB",
		"A{2}",
		"^A$",
		strings.Repeat("A>", maxSelectorSegments) + "A",
		strings.Repeat("A", maxRuleValueLength+1),
	} {
		if pattern, err := compileSelector(selector); err == nil {
			t.Errorf("compileSelector(%q) = %q, want an error", selector, pattern)
		}
	}
}

func TestRuleSQLBindsEveryValue(t *testing.T) {
	rule := mustRule(t, `{"version":1,"match":"any","conditions":[
		{"field":"screen_name","op":"eq","value":"x' OR 1=1 --"},
		{"field":"element_target_text","op":"contains","value":"Book"},
		{"field":"element_path_id","op":"starts_with","value":"home."},
		{"field":"element_target_res_id","op":"ends_with","value":"Pickup"},
		{"field":"element_selector","op":"matches_selector","value":"CardView#cvPickup"}]}`)
	p := newSQLParams(testProjectID)
	got := rule.sql(p)
	want := "((screen_name = {p0:String}) OR (positionCaseInsensitiveUTF8(ifNull(element_target_text, ''), {p1:String}) > 0) OR " +
		"(startsWith(ifNull(element_path_id, ''), {p2:String})) OR (endsWith(ifNull(element_target_res_id, ''), {p3:String})) OR " +
		"(match(element_selector, {p4:String})))"
	if got != want {
		t.Fatalf("rule SQL\n got %s\nwant %s", got, want)
	}
	if p.values["p0"] != "x' OR 1=1 --" || p.values["p4"] != ">CardView(?::eq[(][0-9]+[)])?#cvPickup$" {
		t.Fatalf("params %v", p.values)
	}
	single := mustRule(t, `{"version":1,"match":"all","conditions":[{"field":"event","op":"eq","value":"$tap"}]}`)
	if got := single.sql(newSQLParams(testProjectID)); got != "(event = {p0:String})" {
		t.Fatalf("single condition SQL %s", got)
	}
	all := mustRule(t, `{"version":1,"match":"all","conditions":[{"field":"event","op":"eq","value":"$tap"},{"field":"type","op":"eq","value":"autocapture"}]}`)
	if got := all.sql(newSQLParams(testProjectID)); got != "((event = {p0:String}) AND (type = {p1:String}))" {
		t.Fatalf("all SQL %s", got)
	}
}

func TestRuleNormalizes(t *testing.T) {
	in, err := definedEventInput{Name: "  Pickup tapped ", Rule: json.RawMessage(`{ "conditions": [ {"value":"Home","op":"eq","field":"screen_name"} ],
		"match": "all", "version": 1 }`)}.validate()
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "Pickup tapped" || string(in.Rule) != `{"version":1,"match":"all","conditions":[{"field":"screen_name","op":"eq","value":"Home"}]}` {
		t.Fatalf("normalized %q %s", in.Name, in.Rule)
	}
	if _, err := (definedEventInput{Name: " ", Rule: in.Rule}).validate(); err == nil {
		t.Fatal("blank name accepted")
	}
	if _, err := (definedEventInput{Name: "x", Description: strings.Repeat("d", 1001), Rule: in.Rule}).validate(); err == nil {
		t.Fatal("long description accepted")
	}
}
