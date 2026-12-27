package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"

	"github.com/casefreeze/kit/contract"
	"github.com/stellar/go-stellar-sdk/keypair"
)

// Keys come from the environment, never from the command line, which shells keep in their history.
const (
	officerKey  = "CASEFREEZE_OFFICER_KEY"
	secondKey   = "CASEFREEZE_SECOND_KEY"
	issuerKey   = "CASEFREEZE_ISSUER_KEY"
	reviewerKey = "CASEFREEZE_REVIEWER_KEY"
	holderKey   = "CASEFREEZE_HOLDER_KEY"
)

// keyFrom reads a secret key, or nil when the variable is empty. Its errors never repeat what was
// read.
func keyFrom(env string) (*keypair.Full, error) {
	value := os.Getenv(env)
	if value == "" {
		return nil, nil
	}
	key, err := keypair.ParseFull(value)
	if err != nil {
		return nil, fmt.Errorf("%s does not hold a secret key", env)
	}
	return key, nil
}

// needKey is keyFrom for a key the command cannot do without.
func needKey(env, whose string) (*keypair.Full, error) {
	key, err := keyFrom(env)
	if err == nil && key == nil {
		err = fmt.Errorf("set %s to %s secret key", env, whose)
	}
	return key, err
}

// fingerprintOf hashes a document. Only the hash leaves this machine.
func fingerprintOf(path string) (contract.Fingerprint, error) {
	file, err := os.Open(path)
	if err != nil {
		return contract.Fingerprint{}, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return contract.Fingerprint{}, err
	}
	if size == 0 {
		return contract.Fingerprint{}, fmt.Errorf("%s is empty", path)
	}
	return contract.Fingerprint(hash.Sum(nil)), nil
}
