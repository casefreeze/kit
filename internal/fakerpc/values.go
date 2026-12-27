package fakerpc

import (
	"slices"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Addresses used by tests. None of them has a key anywhere.
var (
	Rules    = contractAddress(1)
	Token    = contractAddress(2)
	Vault    = contractAddress(3)
	Issuer   = accountAddress(4)
	Holder   = accountAddress(5)
	Officer  = accountAddress(6)
	Second   = accountAddress(7)
	Reviewer = accountAddress(8)
)

func contractAddress(n byte) string {
	raw := [32]byte{31: n}
	return strkey.MustEncode(strkey.VersionByteContract, raw[:])
}

func accountAddress(n byte) string {
	raw := [32]byte{31: n}
	return strkey.MustEncode(strkey.VersionByteAccountID, raw[:])
}

// Struct is a contract struct: a map keyed by field name, in the order the network keeps it.
func Struct(fields map[string]xdr.ScVal) xdr.ScVal {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	slices.Sort(names)
	m := make(xdr.ScMap, 0, len(fields))
	for _, name := range names {
		key := xdr.ScSymbol(name)
		m = append(m, xdr.ScMapEntry{Key: xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &key}, Val: fields[name]})
	}
	p := &m
	return xdr.ScVal{Type: xdr.ScValTypeScvMap, Map: &p}
}

// List is a contract Vec.
func List(items ...xdr.ScVal) xdr.ScVal {
	v := xdr.ScVec(items)
	p := &v
	return xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &p}
}

// Address is a C... or G... address.
func Address(address string) xdr.ScVal {
	var sc xdr.ScAddress
	if address[0] == 'C' {
		var id xdr.ContractId
		copy(id[:], strkey.MustDecode(strkey.VersionByteContract, address))
		sc = xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &id}
	} else {
		id := xdr.MustAddress(address)
		sc = xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &id}
	}
	return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &sc}
}

func U32(n uint32) xdr.ScVal {
	v := xdr.Uint32(n)
	return xdr.ScVal{Type: xdr.ScValTypeScvU32, U32: &v}
}

func U64(n uint64) xdr.ScVal {
	v := xdr.Uint64(n)
	return xdr.ScVal{Type: xdr.ScValTypeScvU64, U64: &v}
}

func I128(hi int64, lo uint64) xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvI128, I128: &xdr.Int128Parts{Hi: xdr.Int64(hi), Lo: xdr.Uint64(lo)}}
}

func Bool(b bool) xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvBool, B: &b}
}

// Void is Rust's None.
func Void() xdr.ScVal {
	return xdr.ScVal{Type: xdr.ScValTypeScvVoid}
}

// Hash is 32 bytes all set to n.
func Hash(n byte) xdr.ScVal {
	raw := make(xdr.ScBytes, 32)
	for i := range raw {
		raw[i] = n
	}
	return xdr.ScVal{Type: xdr.ScValTypeScvBytes, Bytes: &raw}
}

// Text is a contract String.
func Text(s string) xdr.ScVal {
	v := xdr.ScString(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvString, Str: &v}
}

// Config is the setup of a deployment, as the contract returns it.
func Config() map[string]xdr.ScVal {
	return map[string]xdr.ScVal{
		"token":            Address(Token),
		"officers":         List(Address(Officer), Address(Second)),
		"reviewer":         Address(Reviewer),
		"emergency_window": U64(90),
		"cooldown":         U64(180),
		"notice":           U64(60),
		"answer_time":      U64(90),
	}
}

// Case is an open case with an order, as the contract returns it.
func Case(holder string) map[string]xdr.ScVal {
	return map[string]xdr.ScVal{
		"holder":      Address(holder),
		"opened_by":   Address(Officer),
		"reason":      Hash(1),
		"order":       Hash(2),
		"court":       Bool(false),
		"ordered_at":  U64(100),
		"taken":       I128(0, 0),
		"expires_at":  U64(0),
		"appeal":      Void(),
		"decision":    Void(),
		"ending":      U32(0),
		"opened_at":   U64(100),
		"appealed_at": U64(0),
		"closed_at":   U64(0),
	}
}

// Symbol is a contract Symbol.
func Symbol(name string) xdr.ScVal {
	s := xdr.ScSymbol(name)
	return xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &s}
}
