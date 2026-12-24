package mail

import (
	"net/textproto"
	"testing"
)

// What whoever invites reads about a refusal must not blame the address for a fault of this server.
func TestReason(t *testing.T) {
	for _, c := range []struct {
		code      int
		msg, want string
	}{
		{550, "5.1.1 no such user", "address"},
		{550, "5.1.8 bad sender domain", ReasonRelay},
		{554, "5.7.8 authentication failed", ReasonRelay},
		{552, "5.2.2 mailbox full", "full"},
		{552, "mailbox full", "full"},
		{552, "5.3.4 message too big", "other"},
		{550, "5.7.1 not wanted", "unwanted"},
	} {
		if got := Reason(&textproto.Error{Code: c.code, Msg: c.msg}); got != c.want {
			t.Errorf("%d %s: %s, want %s", c.code, c.msg, got, c.want)
		}
	}
}
