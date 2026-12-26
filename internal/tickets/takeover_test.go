package tickets

import "testing"

func TestTakingOverAReviewReturnsItToWork(t *testing.T) {
	before := Ticket{AgentID: "agent", Status: InReview, AwaitingDecision: true}
	person := "person"
	after, lines, err := apply(before, Changes{AssigneeID: &person})
	if err != nil || after.Status != InProgress || after.AssigneeID != person || after.AgentID != "" || len(lines) != 2 {
		t.Fatalf("takeover: %+v, %+v, %v", after, lines, err)
	}
}
