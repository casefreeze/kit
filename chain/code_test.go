package chain

import (
	"bytes"
	"testing"

	"github.com/casefreeze/kit/internal/fakerpc"
)

func TestCodeReadsWhatTheContractRuns(t *testing.T) {
	client, server := reads(t, nil)
	if _, err := client.Code(ctx); err == nil {
		t.Error("read code from where there is no contract")
	}
	server.Wasm = map[string][]byte{fakerpc.Rules: []byte("\x00asm rules")}
	got, err := client.Code(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte("\x00asm rules")) {
		t.Errorf("got %q", got)
	}
}
