package main

import "testing"

func TestUUIDv5KnownVector(t *testing.T) {
	// RFC 9562 appendix A.4: DNS namespace, "www.example.com".
	got, err := uuidV5("6ba7b810-9dad-11d1-80b4-00c04fd430c8", "www.example.com")
	if err != nil || got != "2ed6657d-e927-568b-95e1-2665a8aea6a2" {
		t.Fatalf("got %s, %v", got, err)
	}
	if _, err := uuidV5("not-a-uuid", "x"); err == nil {
		t.Fatal("accepted an invalid namespace")
	}
}

func TestPersonIDsAreDeterministicAndScoped(t *testing.T) {
	first, _ := anonymousPersonID(testProject, anonymousID)
	upper, _ := anonymousPersonID(testProject, "C2B9E07A-928F-4125-AB13-BC76F8051AC3")
	other, _ := anonymousPersonID(testProject2, anonymousID)
	user, _ := userPersonID(testProject, anonymousID)
	if first != upper || first == other || first == user {
		t.Fatalf("anonymous %s, uppercase %s, other project %s, user namespace %s", first, upper, other, user)
	}
}

func TestAliasMergesPreviousIdentity(t *testing.T) {
	userPerson, _ := userPersonID(testProject, "new")
	previousPerson, _ := userPersonID(testProject, "old")
	anonPerson, _ := anonymousPersonID(testProject, anonymousID)
	rows, err := identityFor(identityInput{
		projectID: testProject, eventType: "alias", anonymousID: anonymousID,
		userID: "new", previousID: "old", personID: userPerson, updatedAt: "2026-11-28 00:00:00.000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows.distinctIDs) != 3 || len(rows.overrides) != 2 {
		t.Fatalf("got %+v", rows)
	}
	for index, source := range []string{anonPerson, previousPerson} {
		if rows.overrides[index].PersonID != source || rows.overrides[index].CanonicalPersonID != userPerson {
			t.Fatalf("override %d = %+v", index, rows.overrides[index])
		}
	}
	if rows.distinctIDs[2].DistinctIDType != "user_id" || rows.distinctIDs[2].DistinctID != "old" {
		t.Fatalf("previous distinct ID row %+v", rows.distinctIDs[2])
	}
	none, _ := identityFor(identityInput{projectID: testProject, eventType: "track", anonymousID: anonymousID})
	if len(none.distinctIDs)+len(none.overrides) != 0 {
		t.Fatal("track produced identity rows")
	}
}
