// Package fakerpc is a stand-in Stellar RPC server for tests. It answers the three methods the kit
// reads with, in the same encoding the real server uses.
package fakerpc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Server holds what the fake chain says. Set the fields before the first request.
type Server struct {
	URL string
	// Time is the close time of the latest ledger.
	Time int64
	// Call answers one simulated contract call. A non-empty fail is the simulation error.
	Call func(contract, function string, args []xdr.ScVal) (result xdr.ScVal, fail string)
	// Lines holds the trustline flags of each account that has a trustline.
	Lines map[string]uint32
}

// New starts a server that stops when the test ends.
func New(t *testing.T) *Server {
	s := &Server{Time: 500, Lines: map[string]uint32{}}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Transaction string   `json:"transaction"`
				Keys        []string `json:"keys"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var result any
		var err error
		switch request.Method {
		case "getLatestLedger":
			result = map[string]any{"sequence": 1, "closeTime": strconv.FormatInt(s.Time, 10)}
		case "simulateTransaction":
			result, err = s.simulate(request.Params.Transaction)
		case "getLedgerEntries":
			result, err = s.entries(request.Params.Keys)
		default:
			err = fmt.Errorf("unknown method %q", request.Method)
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}
		if err != nil {
			delete(reply, "result")
			reply["error"] = map[string]any{"code": -32000, "message": err.Error()}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(web.Close)
	s.URL = web.URL
	return s
}

func (s *Server) simulate(envelope string) (any, error) {
	var tx xdr.TransactionEnvelope
	if err := xdr.SafeUnmarshalBase64(envelope, &tx); err != nil {
		return nil, err
	}
	call := tx.Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	id := call.ContractAddress.MustContractId()
	contract, err := strkey.Encode(strkey.VersionByteContract, id[:])
	if err != nil {
		return nil, err
	}
	value, fail := s.Call(contract, string(call.FunctionName), call.Args)
	if fail != "" {
		return map[string]any{"error": fail}, nil
	}
	encoded, err := xdr.MarshalBase64(value)
	if err != nil {
		return nil, err
	}
	return map[string]any{"results": []any{map[string]any{"xdr": encoded}}}, nil
}

func (s *Server) entries(keys []string) (any, error) {
	found := []any{}
	for _, encoded := range keys {
		var key xdr.LedgerKey
		if err := xdr.SafeUnmarshalBase64(encoded, &key); err != nil {
			return nil, err
		}
		line := key.MustTrustLine()
		flags, ok := s.Lines[line.AccountId.Address()]
		if !ok {
			continue
		}
		data, err := xdr.MarshalBase64(xdr.LedgerEntryData{
			Type: xdr.LedgerEntryTypeTrustline,
			TrustLine: &xdr.TrustLineEntry{
				AccountId: line.AccountId,
				Asset:     line.Asset,
				Limit:     1,
				Flags:     xdr.Uint32(flags),
			},
		})
		if err != nil {
			return nil, err
		}
		found = append(found, map[string]any{"key": encoded, "xdr": data})
	}
	return map[string]any{"entries": found}, nil
}
