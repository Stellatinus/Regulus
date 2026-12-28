package automation

import "testing"

func TestValidateRefusesATransferThatLeavesItsBounds(t *testing.T) {
	for _, tr := range []Transfer{
		{From: "a", To: "a", Path: "f"},
		{From: "a", To: "b", Path: "/etc/passwd"},
		{From: "a", To: "b", Path: "../f"},
		{From: "a", To: "b", Path: "f", MaxBytes: MaxTransferBytes + 1},
	} {
		found := false
		for _, e := range Validate(Definition{Transfers: []Transfer{tr}}) {
			found = found || len(e.Field) >= 9 && e.Field[:9] == "transfers"
		}
		if !found {
			t.Errorf("accepted %+v", tr)
		}
	}
}
