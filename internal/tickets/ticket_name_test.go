package tickets

import "testing"

func TestTicketName(t *testing.T) {
	for _, words := range []string{"PAY-4", "PAY4", "pay4"} {
		parts := ticketName.FindStringSubmatch(words)
		if len(parts) != 3 || parts[1] != words[:3] || parts[2] != "4" {
			t.Errorf("%q gave %q, want prefix and number", words, parts)
		}
	}
}
