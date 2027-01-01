// Package fakerpc is a stand-in Stellar RPC server for tests. It answers the methods the kit uses,
// in the same encoding the real server uses, and checks signatures as the network would.
package fakerpc

import (
	"crypto/sha256"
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
	// Balances and Offered hold what an account with a trustline has, and how much of it open
	// offers hold.
	Balances, Offered map[string]int64

	// The rest is only used when something is sent.

	// Accounts holds the accounts that exist, Flags their flags, Contracts the contracts deployed
	// and Code the hashes of the code uploaded.
	Accounts  map[string]bool
	Flags     map[string]uint32
	Contracts map[string]bool
	Code      map[[32]byte]bool
	// Keys changes which keys count for an account. An account not in it has only its own.
	Keys map[string]AccountKeys
	// Approvals says who has to approve a call. When nil, the sender does, and the second officer
	// too for the calls two officers make.
	Approvals func(call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry
	// DeployApprovals does the same for creating a contract.
	DeployApprovals func(function xdr.HostFunction) []xdr.SorobanAuthorizationEntry
	// Fee is the resource fee every simulation quotes, and Resources what it says a transaction uses.
	Fee       int64
	Resources xdr.SorobanTransactionData
	// SendStatus answers sendTransaction, and FinalStatus getTransaction. Empty FinalStatus makes
	// getTransaction fail.
	SendStatus, FinalStatus string
	// Result is what a sent contract call returns.
	Result xdr.ScVal
	// Sent holds every transaction received.
	Sent []xdr.TransactionEnvelope
	// Refuses says which transactions the server will not take.
	Refuses func(ops []xdr.Operation) bool
	// OnSend applies the effect of a transaction.
	OnSend func(op xdr.Operation)
	// Wasm is the code each contract runs, for reading it back.
	Wasm map[string][]byte
	// Events is what getEvents serves, EventsPerPage at a time (all at once if zero). StopShort makes
	// it stop making progress.
	Events        []Event
	EventsPerPage int
	StopShort     bool
	// ClassicFrom and ClassicUntil are the first and last ledger in which the server publishes the events
	// of ordinary transactions, fees among them. Zero is no limit.
	ClassicFrom, ClassicUntil uint32
}

// AccountKeys is who can sign for an account, as its ledger entry says.
type AccountKeys struct {
	// Own is the weight of the account's own key, and Needs what a signature has to reach.
	Own, Needs byte
	Others     map[string]uint32
}

func (s *Server) keys(account string) AccountKeys {
	if keys, ok := s.Keys[account]; ok {
		return keys
	}
	return AccountKeys{Own: 1}
}

// counts says whether this key's signature alone is enough for the account.
func (s *Server) counts(account, key string) bool {
	keys := s.keys(account)
	weight := keys.Others[key]
	if key == account {
		weight = uint32(keys.Own)
	}
	return weight > 0 && weight >= uint32(keys.Needs)
}

// New starts a server that stops when the test ends.
func New(t *testing.T) *Server {
	s := &Server{
		Time: 500, Lines: map[string]uint32{}, Balances: map[string]int64{}, Offered: map[string]int64{}, Accounts: map[string]bool{},
		Flags: map[string]uint32{}, Contracts: map[string]bool{}, Code: map[[32]byte]bool{}, Keys: map[string]AccountKeys{},
		Fee: 1000, SendStatus: "PENDING", FinalStatus: "SUCCESS", Result: U64(1),
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Transaction string   `json:"transaction"`
				Keys        []string `json:"keys"`
				Pagination  struct {
					Cursor string `json:"cursor"`
				} `json:"pagination"`
				StartLedger uint32        `json:"startLedger"`
				EndLedger   uint32        `json:"endLedger"`
				Filters     []eventFilter `json:"filters"`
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
		case "getHealth":
			result = s.health()
		case "getEvents":
			if asksForFees(request.Params.Filters) {
				result, err = s.fees(request.Params.StartLedger, request.Params.EndLedger)
			} else {
				result, err = s.events(request.Params.Pagination.Cursor)
			}
		case "simulateTransaction":
			result, err = s.simulate(request.Params.Transaction)
		case "sendTransaction":
			result, err = s.send(request.Params.Transaction)
		case "getTransaction":
			result, err = s.final()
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
	op := tx.Operations()[0].Body.MustInvokeHostFunctionOp()
	if op.HostFunction.Type != xdr.HostFunctionTypeHostFunctionTypeInvokeContract {
		return s.simulateDeploy(op)
	}
	call := op.HostFunction.MustInvokeContract()
	id := call.ContractAddress.MustContractId()
	contract, err := strkey.Encode(strkey.VersionByteContract, id[:])
	if err != nil {
		return nil, err
	}
	value, fail := s.Call(contract, string(call.FunctionName), call.Args)
	if fail != "" {
		return map[string]any{"error": fail}, nil
	}
	// A call that already carries approvals has them checked, as on the real network.
	for _, entry := range op.Auth {
		if err := s.verifyApproval(entry); err != nil {
			return map[string]any{"error": "HostError: Error(Auth, InvalidAction) " + err.Error()}, nil
		}
	}
	// Approvals are recorded only for a call that carries none yet, as on the real network.
	return s.simulated(value, s.approvals(op, call))
}

// simulateDeploy answers a simulation that creates a contract or uploads code.
func (s *Server) simulateDeploy(op xdr.InvokeHostFunctionOp) (any, error) {
	approvals := op.Auth
	if len(approvals) == 0 {
		switch {
		case s.DeployApprovals != nil:
			approvals = s.DeployApprovals(op.HostFunction)
		case op.HostFunction.CreateContractV2 != nil:
			approvals = []xdr.SorobanAuthorizationEntry{CreatedBySender(*op.HostFunction.CreateContractV2)}
		}
	}
	return s.simulated(Void(), approvals)
}

// simulated is the reply to a simulation that went through.
func (s *Server) simulated(value xdr.ScVal, entries []xdr.SorobanAuthorizationEntry) (any, error) {
	encoded, err := xdr.MarshalBase64(value)
	if err != nil {
		return nil, err
	}
	approvals := []string{}
	for _, entry := range entries {
		encodedEntry, err := xdr.MarshalBase64(entry)
		if err != nil {
			return nil, err
		}
		approvals = append(approvals, encodedEntry)
	}
	data, err := xdr.MarshalBase64(s.Resources)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"results":         []any{map[string]any{"xdr": encoded, "auth": approvals}},
		"transactionData": data,
		"minResourceFee":  strconv.FormatInt(s.Fee, 10),
	}, nil
}

func (s *Server) approvals(op xdr.InvokeHostFunctionOp, call xdr.InvokeContractArgs) []xdr.SorobanAuthorizationEntry {
	if len(op.Auth) > 0 {
		return op.Auth
	}
	if s.Approvals != nil {
		return s.Approvals(call)
	}
	approvals := []xdr.SorobanAuthorizationEntry{BySender(call)}
	if call.FunctionName == "freeze_with_order" || call.FunctionName == "release" {
		approvals = append(approvals, ByAddress(call, *call.Args[1].Address))
	}
	return approvals
}

func (s *Server) entries(keys []string) (any, error) {
	found := []any{}
	for _, encoded := range keys {
		var key xdr.LedgerKey
		if err := xdr.SafeUnmarshalBase64(encoded, &key); err != nil {
			return nil, err
		}
		if key.Type == xdr.LedgerEntryTypeContractData || key.Type == xdr.LedgerEntryTypeContractCode {
			entry, err := s.deployed(key)
			if err != nil {
				return nil, err
			}
			if entry != "" {
				found = append(found, map[string]any{"key": encoded, "xdr": entry})
			}
			continue
		}
		if key.Type == xdr.LedgerEntryTypeAccount {
			account := key.MustAccount()
			if !s.Accounts[account.AccountId.Address()] {
				continue
			}
			keys := s.keys(account.AccountId.Address())
			var signers []xdr.Signer
			for address, weight := range keys.Others {
				var signer xdr.SignerKey
				if err := signer.SetAddress(address); err != nil {
					return nil, err
				}
				signers = append(signers, xdr.Signer{Key: signer, Weight: xdr.Uint32(weight)})
			}
			data, err := xdr.MarshalBase64(xdr.LedgerEntryData{
				Type: xdr.LedgerEntryTypeAccount,
				Account: &xdr.AccountEntry{
					AccountId: account.AccountId, SeqNum: 10, Signers: signers,
					Thresholds: xdr.Thresholds{keys.Own, 0, keys.Needs, 0},
					Flags:      xdr.Uint32(s.Flags[account.AccountId.Address()]),
				},
			})
			if err != nil {
				return nil, err
			}
			found = append(found, map[string]any{"key": encoded, "xdr": data})
			continue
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
				Balance:   xdr.Int64(s.Balances[line.AccountId.Address()]),
				Limit:     1 << 62,
				Flags:     xdr.Uint32(flags),
				Ext: xdr.TrustLineEntryExt{V: 1, V1: &xdr.TrustLineEntryV1{
					Liabilities: xdr.Liabilities{Selling: xdr.Int64(s.Offered[line.AccountId.Address()])},
				}},
			},
		})
		if err != nil {
			return nil, err
		}
		found = append(found, map[string]any{"key": encoded, "xdr": data})
	}
	return map[string]any{"entries": found}, nil
}

// deployed is the entry of a contract or its code, or empty when there is none.
func (s *Server) deployed(key xdr.LedgerKey) (string, error) {
	if key.Type == xdr.LedgerEntryTypeContractCode {
		hash := key.MustContractCode().Hash
		for _, wasm := range s.Wasm {
			if sha256.Sum256(wasm) == [32]byte(hash) {
				return xdr.MarshalBase64(xdr.LedgerEntryData{
					Type: key.Type, ContractCode: &xdr.ContractCodeEntry{Hash: hash, Code: wasm},
				})
			}
		}
		if !s.Code[hash] {
			return "", nil
		}
		return xdr.MarshalBase64(xdr.LedgerEntryData{
			Type: key.Type, ContractCode: &xdr.ContractCodeEntry{Hash: hash, Code: []byte{0}},
		})
	}
	data := key.MustContractData()
	address, err := data.Contract.String()
	if err != nil {
		return "", err
	}
	value := Void()
	if wasm, ok := s.Wasm[address]; ok {
		hash := xdr.Hash(sha256.Sum256(wasm))
		value = xdr.ScVal{Type: xdr.ScValTypeScvContractInstance, Instance: &xdr.ScContractInstance{
			Executable: xdr.ContractExecutable{Type: xdr.ContractExecutableTypeContractExecutableWasm, WasmHash: &hash},
		}}
	} else if !s.Contracts[address] {
		return "", nil
	}
	return xdr.MarshalBase64(xdr.LedgerEntryData{
		Type: key.Type,
		ContractData: &xdr.ContractDataEntry{
			Contract: data.Contract, Key: data.Key, Durability: data.Durability, Val: value,
		},
	})
}
