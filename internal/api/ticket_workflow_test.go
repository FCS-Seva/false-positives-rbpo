package api

import (
	"encoding/json"
	"strconv"
	"testing"
)

func TestTicketLifecycle(t *testing.T) {
	f := setup(t)
	requester := f.login(t, "requester_a")
	otherRequester := f.login(t, "requester_b")
	specialist := f.login(t, "specialist_1")
	otherSpecialist := f.login(t, "specialist_2")
	created, path := createWorkflowTicket(t, f, requester)

	readJSON := func(data []byte, target any) {
		t.Helper()
		if err := json.Unmarshal(data, target); err != nil {
			t.Fatal(err)
		}
	}
	var queue []map[string]json.RawMessage
	readJSON(f.request(t, "GET", "/queue", "", specialist, 200), &queue)
	if len(queue) != 1 || len(queue[0]) != 2 || string(queue[0]["id"]) != strconv.FormatInt(created.ID, 10) || queue[0]["created_at"] == nil {
		t.Fatalf("queue must contain only ticket ID and creation time: %v", queue)
	}
	f.request(t, "GET", "/queue", "", requester, 403)
	f.request(t, "GET", path, "", specialist, 404)
	f.request(t, "POST", path+"/messages", `{"body":"Additional context"}`, requester, 201)
	f.request(t, "POST", path+"/claim", `{"expected_version":2}`, specialist, 409)

	claimed := f.request(t, "POST", path+"/claim", `{"expected_version":1}`, specialist, 200)
	requireTicketState(t, claimed, "in_progress", 2)
	if got := string(f.request(t, "GET", "/queue", "", specialist, 200)); got != "[]\n" {
		t.Fatalf("claimed ticket is still in the queue: %s", got)
	}
	f.request(t, "GET", path, "", otherSpecialist, 404)
	f.request(t, "GET", path+"/messages", "", otherRequester, 404)
	f.request(t, "POST", path+"/messages", `{"body":"Have you restarted the app?"}`, specialist, 201)
	f.request(t, "POST", path+"/messages", `{"body":"I have, without success"}`, requester, 201)
	f.request(t, "POST", path+"/notes", `{"body":"Internal triage"}`, specialist, 201)
	f.request(t, "GET", path+"/notes", "", requester, 403)
	f.request(t, "GET", path+"/notes", "", otherSpecialist, 404)

	f.request(t, "POST", path+"/close", `{"expected_version":2,"resolution":"   "}`, specialist, 400)
	closed := f.request(t, "POST", path+"/close", `{"expected_version":2,"resolution":"Reset configuration"}`, specialist, 200)
	requireTicketState(t, closed, "closed", 3)
	f.request(t, "POST", path+"/messages", `{"body":"New detail"}`, requester, 409)
	f.request(t, "POST", path+"/notes", `{"body":"New note"}`, specialist, 409)

	var notes []ticketEntry
	readJSON(f.request(t, "GET", path+"/notes", "", specialist, 200), &notes)
	if len(notes) != 1 || notes[0].Body != "Internal triage" || notes[0].AuthorID == 0 || notes[0].CreatedAt.IsZero() {
		t.Fatalf("unexpected notes: %#v", notes)
	}
	var messages []ticketEntry
	readJSON(f.request(t, "GET", path+"/messages", "", requester, 200), &messages)
	if len(messages) != 3 || messages[0].Body != "Additional context" || messages[1].Body != "Have you restarted the app?" || messages[2].Body != "I have, without success" {
		t.Fatalf("unexpected public messages: %#v", messages)
	}
	if messages[0].AuthorID == 0 || messages[0].AuthorID == messages[1].AuthorID || messages[0].AuthorID != messages[2].AuthorID {
		t.Fatalf("unexpected message authors: %#v", messages)
	}

	f.request(t, "POST", path+"/reopen", `{"expected_version":3,"reason":"Issue returned"}`, specialist, 403)
	reopened := f.request(t, "POST", path+"/reopen", `{"expected_version":3,"reason":"Issue returned"}`, requester, 200)
	requireTicketState(t, reopened, "in_progress", 4)
	requireTicketState(t, f.request(t, "GET", path, "", specialist, 200), "in_progress", 4)
	f.request(t, "GET", path+"/notes", "", requester, 403)
	f.request(t, "POST", path+"/close", `{"expected_version":2,"resolution":"Old resolution"}`, specialist, 409)
	closedAgain := f.request(t, "POST", path+"/close", `{"expected_version":4,"resolution":"Update the app"}`, specialist, 200)
	requireTicketState(t, closedAgain, "closed", 5)

	var history []struct {
		Action  string `json:"action"`
		Detail  string `json:"detail"`
		Version int64  `json:"version"`
	}
	readJSON(f.request(t, "GET", path+"/history", "", requester, 200), &history)
	wantActions := []string{"claimed", "closed", "reopened", "closed"}
	wantDetails := []string{"", "Reset configuration", "Issue returned", "Update the app"}
	if len(history) != len(wantActions) {
		t.Fatalf("unexpected history length: %d", len(history))
	}
	for i, e := range history {
		if e.Action != wantActions[i] || e.Detail != wantDetails[i] || e.Version != int64(i+2) {
			t.Fatalf("unexpected event %d: %#v", i, e)
		}
	}
	f.request(t, "GET", path+"/history", "", otherSpecialist, 404)
}

func createWorkflowTicket(t *testing.T, f fixture, token string) (ticket, string) {
	t.Helper()
	data := f.request(t, "POST", "/tickets", `{"title":"Application issue","description":"The application fails on startup"}`, token, 201)
	created := requireTicketState(t, data, "new", 1)
	return created, "/tickets/" + strconv.FormatInt(created.ID, 10)
}

func requireTicketState(t *testing.T, data []byte, status string, version int64) ticket {
	t.Helper()
	var got ticket
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID <= 0 || got.Status != status || got.Version != version {
		t.Fatalf("ticket state is %s version %d, want %s version %d: %s", got.Status, got.Version, status, version, data)
	}
	return got
}
