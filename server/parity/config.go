package main

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/risyadul/path/server/internal/clickhouse"
)

// Mixpanel Query API hosts per data residency region
// (https://docs.mixpanel.com/reference/overview).
var mixpanelRegions = map[string]string{
	"us": "https://mixpanel.com/api/query",
	"eu": "https://eu.mixpanel.com/api/query",
	"in": "https://in.mixpanel.com/api/query",
}

const (
	defaultLookbackDays = 16
	maxLookbackDays     = 60
	defaultSettleHours  = 2
	// Mixpanel allows 60 Query API calls per hour per project; keep headroom
	// for people using the same project's API by hand.
	defaultQueriesPerHour = 50
	maxQueriesPerHour     = 60
	// /events/names returns 255 names by default.
	defaultMaxEvents = 255
	maxMaxEvents     = 1000
	// Segmentation is one request per event, so it gets a smaller default.
	defaultSegmentationEvents = 60
)

type filter struct {
	appID            string
	appVersionPrefix string
	sdkName          string
	propertyKey      string
	propertyValue    string
	excludeEvents    map[string]bool
}

type config struct {
	clickHouseURL      *url.URL
	clickHouseUser     string
	clickHousePassword string

	projectID string // Path project UUID

	mixpanelBase        string
	mixpanelProjectID   string
	mixpanelWorkspaceID string
	mixpanelUser        string
	mixpanelSecret      string
	mixpanelWhere       string
	location            *time.Location
	queriesPerHour      int
	maxEvents           int

	lookbackDays int
	settle       time.Duration
	runAtHour    int
	runAtMinute  int

	filter filter
}

// String never prints credentials.
func (c config) String() string {
	return fmt.Sprintf("parity config{project %s, mixpanel project %s at %s, timezone %s, lookback %d days, segmentation %t}",
		c.projectID, c.mixpanelProjectID, c.mixpanelBase, c.location, c.lookbackDays, c.mixpanelWhere != "")
}

func loadConfig(getenv func(string) string) (config, error) {
	var cfg config
	var err error
	if cfg.clickHouseURL, err = clickhouse.ParseOrigin(getenv("CLICKHOUSE_URL")); err != nil {
		return config{}, err
	}
	cfg.clickHouseUser = cmp.Or(getenv("CLICKHOUSE_USER"), "path_parity")
	cfg.clickHousePassword = getenv("CLICKHOUSE_PASSWORD")
	if cfg.clickHousePassword == "" {
		return config{}, errors.New("CLICKHOUSE_PASSWORD is required (CLICKHOUSE_PARITY_PASSWORD in deploy/.env)")
	}

	projectID, ok := canonicalUUID(getenv("PATH_PARITY_PROJECT_ID"))
	if !ok {
		return config{}, errors.New("PATH_PARITY_PROJECT_ID must be the Path project's UUID")
	}
	cfg.projectID = projectID

	if cfg.mixpanelBase, err = mixpanelBase(getenv); err != nil {
		return config{}, err
	}
	cfg.mixpanelProjectID = getenv("PATH_MIXPANEL_PROJECT_ID")
	if !isPositiveInteger(cfg.mixpanelProjectID) {
		return config{}, errors.New("PATH_MIXPANEL_PROJECT_ID must be the numeric Mixpanel project ID")
	}
	cfg.mixpanelWorkspaceID = getenv("PATH_MIXPANEL_WORKSPACE_ID")
	if cfg.mixpanelWorkspaceID != "" && !isPositiveInteger(cfg.mixpanelWorkspaceID) {
		return config{}, errors.New("PATH_MIXPANEL_WORKSPACE_ID must be numeric when set")
	}
	cfg.mixpanelUser = getenv("PATH_MIXPANEL_SERVICE_ACCOUNT_USER")
	cfg.mixpanelSecret = getenv("PATH_MIXPANEL_SERVICE_ACCOUNT_SECRET")
	if cfg.mixpanelUser == "" || cfg.mixpanelSecret == "" {
		return config{}, errors.New("PATH_MIXPANEL_SERVICE_ACCOUNT_USER and PATH_MIXPANEL_SERVICE_ACCOUNT_SECRET are required")
	}
	cfg.mixpanelWhere = getenv("PATH_MIXPANEL_WHERE")
	if len(cfg.mixpanelWhere) > 2000 {
		return config{}, errors.New("PATH_MIXPANEL_WHERE must be at most 2,000 bytes")
	}
	if cfg.location, err = time.LoadLocation(cmp.Or(getenv("PATH_MIXPANEL_TIMEZONE"), "UTC")); err != nil {
		return config{}, errors.New("PATH_MIXPANEL_TIMEZONE must be an IANA timezone, the same as the Mixpanel project's timezone")
	}
	if cfg.queriesPerHour, err = intSetting(getenv, "PATH_MIXPANEL_MAX_QUERIES_PER_HOUR", defaultQueriesPerHour, 1, maxQueriesPerHour); err != nil {
		return config{}, err
	}
	maxEventsDefault := defaultMaxEvents
	if cfg.mixpanelWhere != "" {
		maxEventsDefault = defaultSegmentationEvents
	}
	if cfg.maxEvents, err = intSetting(getenv, "PATH_PARITY_MAX_EVENTS", maxEventsDefault, 1, maxMaxEvents); err != nil {
		return config{}, err
	}
	if cfg.lookbackDays, err = intSetting(getenv, "PATH_PARITY_LOOKBACK_DAYS", defaultLookbackDays, 1, maxLookbackDays); err != nil {
		return config{}, err
	}
	settleHours, err := intSetting(getenv, "PATH_PARITY_SETTLE_HOURS", defaultSettleHours, 0, 48)
	if err != nil {
		return config{}, err
	}
	cfg.settle = time.Duration(settleHours) * time.Hour
	if cfg.runAtHour, cfg.runAtMinute, err = parseClock(cmp.Or(getenv("PATH_PARITY_RUN_AT"), "03:00")); err != nil {
		return config{}, err
	}
	if cfg.filter, err = loadFilter(getenv); err != nil {
		return config{}, err
	}
	return cfg, nil
}

func mixpanelBase(getenv func(string) string) (string, error) {
	if override := getenv("PATH_MIXPANEL_API_URL"); override != "" {
		// For tests against a fake Mixpanel. Plain HTTP would send the
		// service account secret unencrypted, so it needs an explicit opt-in.
		u, err := url.Parse(override)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			(u.Scheme != "https" && !(u.Scheme == "http" && getenv("PATH_MIXPANEL_ALLOW_INSECURE_URL") == "1")) {
			return "", errors.New("PATH_MIXPANEL_API_URL must be an https URL without credentials or query")
		}
		return strings.TrimRight(u.String(), "/"), nil
	}
	region := cmp.Or(getenv("PATH_MIXPANEL_REGION"), "us")
	base, ok := mixpanelRegions[region]
	if !ok {
		return "", errors.New("PATH_MIXPANEL_REGION must be us, eu or in")
	}
	return base, nil
}

func loadFilter(getenv func(string) string) (filter, error) {
	f := filter{
		appID:            getenv("PATH_PARITY_APP_ID"),
		appVersionPrefix: getenv("PATH_PARITY_APP_VERSION_PREFIX"),
		sdkName:          getenv("PATH_PARITY_SDK_NAME"),
		excludeEvents:    map[string]bool{},
	}
	for _, value := range []string{f.appID, f.appVersionPrefix, f.sdkName} {
		if utf8.RuneCountInString(value) > 255 {
			return filter{}, errors.New("PATH_PARITY_APP_ID, PATH_PARITY_APP_VERSION_PREFIX and PATH_PARITY_SDK_NAME must be at most 255 characters")
		}
	}
	if property := getenv("PATH_PARITY_PROPERTY"); property != "" {
		key, value, ok := strings.Cut(property, "=")
		if !ok || key == "" || utf8.RuneCountInString(key) > 255 || utf8.RuneCountInString(value) > 255 {
			return filter{}, errors.New("PATH_PARITY_PROPERTY must be key=value")
		}
		f.propertyKey, f.propertyValue = key, value
	}
	for _, name := range strings.Split(getenv("PATH_PARITY_EXCLUDE_EVENTS"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			f.excludeEvents[name] = true
		}
	}
	return f, nil
}

// compared reports whether an event name takes part in the comparison.
// Names starting with "$" are tool-reserved on both sides (Mixpanel's
// $identify, $ae_session; Path's $tap, $screen) and never compared.
func (f filter) compared(event string) bool {
	return event != "" && !strings.HasPrefix(event, "$") && !f.excludeEvents[event]
}

func intSetting(getenv func(string) string, key string, fallback, low, high int) (int, error) {
	value := getenv(key)
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < low || n > high {
		return 0, fmt.Errorf("%s must be an integer from %d to %d", key, low, high)
	}
	return n, nil
}

func parseClock(value string) (int, int, error) {
	t, err := time.Parse("15:04", value)
	if err != nil {
		return 0, 0, errors.New("PATH_PARITY_RUN_AT must be HH:MM (24-hour, Mixpanel project timezone)")
	}
	return t.Hour(), t.Minute(), nil
}

func isPositiveInteger(value string) bool {
	n, err := strconv.ParseUint(value, 10, 63)
	return err == nil && n > 0
}

func canonicalUUID(value string) (string, bool) {
	value = strings.ToLower(value)
	if len(value) != 36 {
		return "", false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return "", false
			}
		default:
			if !strings.ContainsRune("0123456789abcdef", r) {
				return "", false
			}
		}
	}
	return value, true
}
