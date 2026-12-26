package main

import (
	"path/filepath"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// holding is a live case whose holder has 100 tokens that can be taken back.
func holding(t *testing.T) *live {
	l := liveCase(t)
	l.server.Lines[fakerpc.Holder] = 4
	l.server.Balances[fakerpc.Holder] = 100_0000000
	l.after = func() {
		l.fields["taken"] = fakerpc.I128(0, 25_5000000)
		l.server.Balances[fakerpc.Holder] = 74_5000000
	}
	return l
}

// refusing makes the contract refuse a clawback with the given error number.
func (l *live) refusing(message string) {
	answer := l.server.Call
	l.server.Call = func(id, function string, args []xdr.ScVal) (xdr.ScVal, string) {
		if function == "clawback" {
			return xdr.ScVal{}, message
		}
		return answer(id, function, args)
	}
}

func TestClawbackShowsFirstAndNeedsNoKey(t *testing.T) {
	l := holding(t)
	keys(t, nil, nil, nil)
	code, out, errs := l.on("clawback", "--amount", "25.5")
	says(t, code, out, errs, exitComplete, "to be taken             25.5000000 FAIR", "the holder has          100.0000000",
		"Nothing was taken", "cannot be undone")
	if len(l.server.Sent) != 0 {
		t.Error("something was sent without --yes")
	}
}

func TestClawbackTakes(t *testing.T) {
	l := holding(t)
	code, out, errs := l.on("clawback", "--amount", "25.5", "--yes")
	says(t, code, out, errs, exitComplete, "taken 25.5000000 FAIR", "stays open", "taken under it so far: 25.5000000",
		"74.5000000 left")
	if got := l.sent(t, "clawback")[3].MustI128().Lo; got != 25_5000000 {
		t.Errorf("sent %d", got)
	}
	// Running the same command again takes nothing.
	code, out, errs = l.on("clawback", "--amount", "25.5", "--yes")
	says(t, code, out, errs, exitFailed, "already been taken", "25.5000000", "--another")
	if len(l.server.Sent) != 1 {
		t.Errorf("%d sent", len(l.server.Sent))
	}
	code, out, errs = l.on("clawback", "--amount", "25.5", "--yes", "--another")
	says(t, code, out, errs, exitComplete, "taken 25.5000000")
	if len(l.server.Sent) != 2 {
		t.Errorf("%d sent", len(l.server.Sent))
	}
}

func TestClawbackSaysWhyTheTokenRefused(t *testing.T) {
	l := holding(t)
	l.server.Offered[fakerpc.Holder] = 90_0000000
	l.refusing("HostError: Error(Contract, #17)")
	for _, more := range [][]string{nil, {"--yes"}} {
		code, out, errs := l.on("clawback", append([]string{"--amount", "25.5"}, more...)...)
		says(t, code, out, errs, exitFailed, "90.0000000 is held by open offers", "full revoke")
	}
	if len(l.server.Sent) != 0 {
		t.Error("something was sent")
	}
}

func TestClawbackThatMayNotHaveGoneThroughSaysWhatToDo(t *testing.T) {
	l := holding(t)
	l.server.FinalStatus = ""
	code, out, errs := l.on("clawback", "--amount", "1", "--yes")
	says(t, code, out, errs, exitFailed, "Tokens may have been taken", "without --yes")
}

func TestClawbackMistakesSendNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"no amount":       {[]string{"--yes"}, "usage"},
		"nothing":         {[]string{"--amount", "0", "--yes"}, "above zero"},
		"negative":        {[]string{"--amount", "-5", "--yes"}, "above zero"},
		"a comma":         {[]string{"--amount", "1,000", "--yes"}, "above zero"},
		"too many places": {[]string{"--amount", "0.00000001", "--yes"}, "above zero"},
	} {
		l := holding(t)
		code, out, errs := l.on("clawback", tt.args...)
		says(t, code, out, errs, exitFailed, tt.want)
		if len(l.server.Sent) != 0 {
			t.Errorf("%s: sent", name)
		}
	}
	l := holding(t)
	t.Setenv(secondKey, "")
	code, out, errs := l.on("clawback", "--amount", "1", "--yes")
	says(t, code, out, errs, exitFailed, secondKey)
}

func TestClawbackByTwoOfficersOnTwoComputers(t *testing.T) {
	l := holding(t)
	request := filepath.Join(t.TempDir(), "request.txt")
	command := func(args ...string) (int, string, string) {
		return casefreeze(append(args, "--contract", fakerpc.Rules, "--rpc", l.server.URL)...)
	}

	keys(t, nil, nil, nil)
	prepare := []string{"prepare-clawback", "--officer", l.officer.Address(), "--second", l.second.Address(),
		"--case", "3", "--amount", "25.5", "--out", request}
	code, out, errs := command(append(prepare, "--holder", fakerpc.Reviewer)...)
	says(t, code, out, errs, exitFailed, "another holder")
	code, out, errs = command(append(prepare, "--holder", fakerpc.Holder)...)
	says(t, code, out, errs, exitComplete, "take tokens under  case 3", fakerpc.Holder, "25.5000000 FAIR",
		"cannot be undone", "Nothing is taken yet")

	keys(t, nil, l.second, nil)
	approve := []string{"approve", "--request", request, "--sign", "--holder", fakerpc.Holder}
	code, out, errs = command(approve...)
	says(t, code, out, errs, exitFailed, "a clawback, --holder and --amount")
	code, out, errs = command(append(approve, "--amount", "2.5")...)
	says(t, code, out, errs, exitFailed, "takes 25.5000000, not 2.5000000", "nothing was signed")
	code, out, errs = command("approve", "--request", request, "--sign", "--holder", fakerpc.Reviewer, "--amount", "25.5")
	says(t, code, out, errs, exitFailed, "another holder", "nothing was signed")
	code, out, errs = command(append(approve, "--amount", "25.5")...)
	says(t, code, out, errs, exitComplete, "the ones you named", "Signed")

	keys(t, l.officer, nil, nil)
	code, out, errs = command("submit", "--request", request)
	says(t, code, out, errs, exitComplete, "taken 25.5000000 FAIR", "74.5000000 left")
	l.sent(t, "clawback")
	code, out, errs = command("submit", "--request", request)
	says(t, code, out, errs, exitFailed, "already been taken")
	if len(l.server.Sent) != 1 {
		t.Errorf("%d sent", len(l.server.Sent))
	}
}
