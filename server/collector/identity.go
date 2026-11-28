package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strings"
)

// uuidV5 derives a name-based UUID (RFC 9562 section 5.5) in the namespace of
// a canonical UUID string.
func uuidV5(namespace, name string) (string, error) {
	space, err := parseUUID(namespace)
	if err != nil {
		return "", err
	}
	hash := sha1.New()
	hash.Write(space[:])
	hash.Write([]byte(name))
	var id [16]byte
	copy(id[:], hash.Sum(nil))
	id[6] = id[6]&0x0f | 0x50
	id[8] = id[8]&0x3f | 0x80
	return formatUUID(id), nil
}

func parseUUID(value string) ([16]byte, error) {
	var id [16]byte
	compact := strings.ReplaceAll(value, "-", "")
	if len(value) != 36 || len(compact) != 32 {
		return id, fmt.Errorf("invalid UUID")
	}
	if _, err := hex.Decode(id[:], []byte(compact)); err != nil {
		return id, fmt.Errorf("invalid UUID")
	}
	return id, nil
}

func formatUUID(id [16]byte) string {
	text := hex.EncodeToString(id[:])
	return text[:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:]
}

// userPersonID and anonymousPersonID are deterministic, so ingest never looks
// up identities. Queries resolve merges through person_overrides.
func userPersonID(projectID, userID string) (string, error) {
	return uuidV5(projectID, "user:"+userID)
}

func anonymousPersonID(projectID, anonymousID string) (string, error) {
	return uuidV5(projectID, "anon:"+strings.ToLower(anonymousID))
}

// personIDFor picks the user person when the event carries a user ID.
func personIDFor(projectID, userID, anonymousID string) (string, error) {
	if userID != "" {
		return userPersonID(projectID, userID)
	}
	return anonymousPersonID(projectID, anonymousID)
}

type identityRows struct {
	distinctIDs []distinctIDRow
	overrides   []overrideRow
}

type distinctIDRow struct {
	ProjectID      string `json:"project_id"`
	DistinctIDType string `json:"distinct_id_type"`
	DistinctID     string `json:"distinct_id"`
	PersonID       string `json:"person_id"`
	UpdatedAt      string `json:"updated_at"`
}

type overrideRow struct {
	ProjectID         string `json:"project_id"`
	PersonID          string `json:"person_id"`
	CanonicalPersonID string `json:"canonical_person_id"`
	UpdatedAt         string `json:"updated_at"`
}

type identityInput struct {
	projectID   string
	eventType   string
	anonymousID string
	userID      string
	previousID  string
	personID    string
	updatedAt   string
}

// identityFor returns the rows an identify or alias event adds: both distinct
// IDs point at the user person and the anonymous person merges into it. An
// alias also merges the person of its previous user ID.
func identityFor(in identityInput) (identityRows, error) {
	if in.eventType != "identify" && in.eventType != "alias" {
		return identityRows{}, nil
	}
	anonymousPerson, err := anonymousPersonID(in.projectID, in.anonymousID)
	if err != nil {
		return identityRows{}, err
	}
	rows := identityRows{
		distinctIDs: []distinctIDRow{
			{in.projectID, "anonymous_id", strings.ToLower(in.anonymousID), in.personID, in.updatedAt},
			{in.projectID, "user_id", in.userID, in.personID, in.updatedAt},
		},
		overrides: []overrideRow{{in.projectID, anonymousPerson, in.personID, in.updatedAt}},
	}
	if in.eventType != "alias" || in.previousID == in.userID {
		return rows, nil
	}
	previousPerson, err := userPersonID(in.projectID, in.previousID)
	if err != nil {
		return identityRows{}, err
	}
	rows.distinctIDs = append(rows.distinctIDs, distinctIDRow{in.projectID, "user_id", in.previousID, in.personID, in.updatedAt})
	rows.overrides = append(rows.overrides, overrideRow{in.projectID, previousPerson, in.personID, in.updatedAt})
	return rows, nil
}
