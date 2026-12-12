package harness

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
)

// flmntReleaseKey is the public half of the key flmnt's release job signs compose.yaml and the evidence bundle with
// (FLMNT-SEC-13, own-key signing, flmnt decision f1530c7d), copied from mmmnt/flmnt's ci/signing/flmnt.pub.
//
//go:embed flmnt.pub
var flmntReleaseKey string

// TrustedKey is the key a baseline must be signed by; a test points it at a throwaway key.
var TrustedKey = flmntReleaseKey

// VerifyFile checks path against path+".sig", the base64 ASN.1 ECDSA signature of its SHA-256 that
// `cosign sign-blob --output-signature` writes, under TrustedKey.
func VerifyFile(path string) error {
	refuse := func(why string) error {
		return fmt.Errorf("%s is not signed by flmnt's release key (%s); refusing to run it", path, why)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return refuse(err.Error())
	}
	sig, err := os.ReadFile(path + ".sig")
	if err != nil {
		return refuse("no signature beside it")
	}
	der, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil {
		return refuse("the signature is not base64")
	}
	key, err := trustedKey()
	if err != nil {
		return err
	}
	sum := sha256.Sum256(body)
	if !ecdsa.VerifyASN1(key, sum[:], der) {
		return refuse("the signature does not verify")
	}
	return nil
}

func trustedKey() (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(TrustedKey))
	if block == nil {
		return nil, errors.New("flmnt's release key is not PEM")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("flmnt's release key is not an ECDSA key")
	}
	return key, nil
}
