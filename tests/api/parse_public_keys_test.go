package api

import (
	"bytes"
	stdecdsa "crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"sync"
	"testing"

	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/curve"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/ecdsa"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/privatekey"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/publickey"
	Signature "github.com/starkbank/ecdsa-go/v2/ellipticcurve/signature"
	Error "github.com/starkinfra/core-go/starkcore/error"
	"github.com/starkinfra/core-go/starkcore/user/publicuser"
	"github.com/starkinfra/core-go/starkcore/utils/cache"
	"github.com/starkinfra/core-go/starkcore/utils/hosts"
	"github.com/starkinfra/core-go/starkcore/utils/parse"
	"github.com/starkinfra/core-go/tests/utils"
)

const publicKeysContent = "{\"event\": {}}"

func newKey() privatekey.PrivateKey {
	return privatekey.New(curve.Secp256k1)
}

type stubTransport struct {
	lock    sync.Mutex
	body    []byte
	status  int
	failure error
	queries []string
}

func (s *stubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.lock.Lock()
	s.queries = append(s.queries, req.URL.RawQuery)
	body := s.body
	status := s.status
	failure := s.failure
	s.lock.Unlock()
	if failure != nil {
		return nil, failure
	}
	if status == 0 {
		status = 200
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(bytes.NewReader(body)),
		Header:     http.Header{},
		Request:    req,
	}, nil
}

func stubPublicKeys(t *testing.T, privateKeys ...privatekey.PrivateKey) *stubTransport {
	pems := []string{}
	for _, privateKey := range privateKeys {
		pems = append(pems, privateKey.PublicKey().ToPem())
	}
	return stubPems(t, pems...)
}

func stubPems(t *testing.T, pems ...string) *stubTransport {
	items := []map[string]string{}
	for _, pem := range pems {
		items = append(items, map[string]string{"content": pem})
	}
	body, _ := json.Marshal(map[string]interface{}{"publicKeys": items})
	stub := &stubTransport{body: body}
	original := http.DefaultTransport
	http.DefaultTransport = stub
	delete(cache.Cache, "stark-public-key")
	t.Cleanup(func() {
		http.DefaultTransport = original
		delete(cache.Cache, "stark-public-key")
	})
	return stub
}

func verifySignature(signature string) []Error.StarkError {
	return verifyContent(publicKeysContent, signature)
}

func verifyContent(content string, signature string) []Error.StarkError {
	_, err := parse.Verify(content, signature, utils.SdkVersion, utils.ApiVersion, utils.Language, utils.Timeout, hosts.Infra, publicuser.PublicUser{Environment: "sandbox"})
	return err.Errors
}

func verifyWith(signer privatekey.PrivateKey) []Error.StarkError {
	return verifySignature(ecdsa.Sign(publicKeysContent, &signer).ToBase64())
}

func newKeys(count int) []privatekey.PrivateKey {
	keys := []privatekey.PrivateKey{}
	for i := 0; i < count; i++ {
		keys = append(keys, newKey())
	}
	return keys
}

func isInvalidSignature(errors []Error.StarkError) bool {
	return len(errors) == 1 && errors[0].Code == "invalidSignatureError"
}

func TestSignatureFromSecondKeyIsAccepted(t *testing.T) {
	second := newKey()
	stub := stubPublicKeys(t, newKey(), second)

	errors := verifyWith(second)

	if errors != nil {
		t.Errorf("signature from the second key rejected: %v", errors)
	}
	if len(stub.queries) != 1 || stub.queries[0] != "limit=10" {
		t.Errorf("expected one request with limit=10, got %v", stub.queries)
	}
}

func TestSignatureFromTenthKeyIsAcceptedWithOneRequest(t *testing.T) {
	keys := newKeys(10)
	stub := stubPublicKeys(t, keys...)

	errors := verifyWith(keys[9])

	if errors != nil || len(stub.queries) != 1 {
		t.Errorf("expected acceptance of the tenth key after 1 request, got %v and %d requests", errors, len(stub.queries))
	}
}

func TestCachedKeyIsUsedWithoutRequest(t *testing.T) {
	signer := newKey()
	stub := stubPublicKeys(t, newKey())
	cache.Cache["stark-public-key"] = signer.PublicKey()

	errors := verifyWith(signer)

	if errors != nil || len(stub.queries) != 0 {
		t.Errorf("expected acceptance with no request, got %v and %d requests", errors, len(stub.queries))
	}
}

func TestStaleCacheIsRefetchedAndReplaced(t *testing.T) {
	newest := newKey()
	signer := newKey()
	stub := stubPublicKeys(t, newest, signer)
	cache.Cache["stark-public-key"] = newKey().PublicKey()

	errors := verifyWith(signer)

	if errors != nil || len(stub.queries) != 1 {
		t.Errorf("expected acceptance after 1 refetch, got %v and %d requests", errors, len(stub.queries))
	}
	if cache.Cache["stark-public-key"].(publickey.PublicKey).ToPem() != newest.PublicKey().ToPem() {
		t.Errorf("cache should hold the newest key")
	}
}

func TestKeyNoLongerListedIsRejected(t *testing.T) {
	newest := newKey()
	older := newKey()
	stub := stubPublicKeys(t, newest, older)
	if errors := verifyWith(older); errors != nil {
		t.Fatalf("a listed key should be accepted before it stops being listed, got %v", errors)
	}
	stub.body, _ = json.Marshal(map[string]interface{}{"publicKeys": []map[string]string{{"content": newest.PublicKey().ToPem()}}})

	if errors := verifyWith(older); !isInvalidSignature(errors) {
		t.Errorf("a key the API no longer lists should be rejected, got %v", errors)
	}
}

func TestNoMatchRefetchesExactlyOnceAndFails(t *testing.T) {
	stub := stubPublicKeys(t, newKey(), newKey())
	cache.Cache["stark-public-key"] = newKey().PublicKey()

	errors := verifyWith(newKey())

	if !isInvalidSignature(errors) || errors[0].Message != "The provided signature and content do not match the public key" {
		t.Fatalf("expected the invalid signature error, got %v", errors)
	}
	if len(stub.queries) != 1 {
		t.Errorf("expected exactly 1 refetch, got %d", len(stub.queries))
	}
}

func TestTamperedContentIsRejected(t *testing.T) {
	signer := newKey()
	stubPublicKeys(t, signer)
	signature := ecdsa.Sign(publicKeysContent, &signer).ToBase64()

	if errors := verifyContent("{\"event\": {\"tampered\": true}}", signature); !isInvalidSignature(errors) {
		t.Errorf("expected the invalid signature error, got %v", errors)
	}
}

func TestEmptyListIsInvalidSignatureAndClearsTheCache(t *testing.T) {
	stub := stubPublicKeys(t)
	cache.Cache["stark-public-key"] = newKey().PublicKey()

	errors := verifyWith(newKey())

	if !isInvalidSignature(errors) || len(stub.queries) != 1 {
		t.Errorf("expected the invalid signature error after 1 request, got %v and %d requests", errors, len(stub.queries))
	}
	if _, isCached := cache.Cache["stark-public-key"]; isCached {
		t.Errorf("an empty list should discard the cached key")
	}
}

func runConcurrently(workerCount int, work func(worker int)) {
	var group sync.WaitGroup
	for worker := 0; worker < workerCount; worker++ {
		group.Add(1)
		go func(worker int) {
			defer group.Done()
			work(worker)
		}(worker)
	}
	group.Wait()
}

func TestConcurrentVerifyWithOlderKeyHasNoDataRace(t *testing.T) {
	keys := newKeys(3)
	stubPublicKeys(t, keys...)
	cache.Cache["stark-public-key"] = keys[0].PublicKey()
	signatures := []string{
		ecdsa.Sign(publicKeysContent, &keys[0]).ToBase64(),
		ecdsa.Sign(publicKeysContent, &keys[2]).ToBase64(),
	}

	runConcurrently(32, func(worker int) {
		for i := 0; i < 20; i++ {
			if errors := verifySignature(signatures[worker%2]); errors != nil {
				t.Errorf("signature rejected: %v", errors)
				return
			}
		}
	})
}

func TestMalformedSignatureIsRejectedWithoutPanicOrRequest(t *testing.T) {
	// Garbage, truncated DER, and well-formed DER with the wrong structure (lone INTEGER, SEQUENCE of NULLs).
	for _, signature := range []string{"", "not-base64!!", "MEQ=", "AgEB", "MAQwADAA"} {
		signature := signature
		t.Run(signature, func(t *testing.T) {
			stub := stubPublicKeys(t, newKey())
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Errorf("panic: %v", recovered)
				}
			}()

			errors := verifySignature(signature)

			if !isInvalidSignature(errors) || errors[0].Message != "The provided signature is not valid" {
				t.Errorf("expected the malformed signature error, got %v", errors)
			}
			if len(stub.queries) != 0 {
				t.Errorf("expected no request, got %d", len(stub.queries))
			}
		})
	}
}

// Well-formed DER with r equal to zero is rejected by ecdsa.Verify, after the public key GET.
func TestOutOfRangeSignatureIsRejectedAfterOneRequest(t *testing.T) {
	stub := stubPublicKeys(t, newKey())
	der, err := asn1.Marshal(struct{ R, S *big.Int }{big.NewInt(0), big.NewInt(1)})
	if err != nil {
		t.Fatal(err)
	}

	errors := verifySignature(base64.StdEncoding.EncodeToString(der))

	if !isInvalidSignature(errors) || len(stub.queries) != 1 {
		t.Errorf("expected the invalid signature error after 1 request, got %v and %d requests", errors, len(stub.queries))
	}
}

const unparseablePem = "-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----\n"

func foreignPem(t *testing.T, algorithm string) string {
	var publicKey interface{}
	switch algorithm {
	case "rsa":
		rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		publicKey = &rsaKey.PublicKey
	case "p256":
		p256Key, err := stdecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		publicKey = &p256Key.PublicKey
	}
	der, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func pemsWithBadKeyAt(keys []privatekey.PrivateKey, position int, bad string) []string {
	pems := []string{}
	for _, key := range keys {
		pems = append(pems, key.PublicKey().ToPem())
	}
	return append(pems[:position], append([]string{bad}, pems[position:]...)...)
}

func TestKeysTheLibraryCannotUseAreSkipped(t *testing.T) {
	keys := newKeys(5)
	cases := []struct {
		name     string
		bad      string
		position int
	}{
		{"unparseable", unparseablePem, 2},
		{"rsa", foreignPem(t, "rsa"), 2},
		{"p256 first", foreignPem(t, "p256"), 0},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			stubPems(t, pemsWithBadKeyAt(keys, c.position, c.bad)...)

			if errors := verifyWith(keys[3]); errors != nil {
				t.Errorf("signature rejected: %v", errors)
			}
			cached, isCached := cache.Cache["stark-public-key"].(publickey.PublicKey)
			if !isCached || cached.ToPem() != keys[0].PublicKey().ToPem() {
				t.Errorf("the cache should hold the first usable key, not the unusable one")
			}
		})
	}
}

func TestEntriesWithoutContentAreSkipped(t *testing.T) {
	signer := newKey()
	stub := stubPublicKeys(t)
	entries := []interface{}{nil, map[string]string{}, map[string]string{"content": signer.PublicKey().ToPem()}}
	stub.body, _ = json.Marshal(map[string]interface{}{"publicKeys": entries})

	if errors := verifyWith(signer); errors != nil {
		t.Errorf("a valid key after malformed entries should verify, got %v", errors)
	}
}

func TestFirstUsableKeyIsTheOneCached(t *testing.T) {
	second := newKey()
	third := newKey()
	stub := stubPems(t, unparseablePem, foreignPem(t, "p256"), second.PublicKey().ToPem(), third.PublicKey().ToPem())

	verifyWith(third)
	errors := verifyWith(second)

	cached, isCached := cache.Cache["stark-public-key"].(publickey.PublicKey)
	if !isCached || cached.ToPem() != second.PublicKey().ToPem() {
		t.Errorf("the cache should hold the first usable key")
	}
	if errors != nil || len(stub.queries) != 1 {
		t.Errorf("expected acceptance by the cached key with no new request, got %v and %d requests", errors, len(stub.queries))
	}
}

func TestListWithoutUsableKeyDiscardsTheCachedKey(t *testing.T) {
	stubPems(t, unparseablePem, foreignPem(t, "rsa"))
	cache.Cache["stark-public-key"] = newKey().PublicKey()

	errors := verifyWith(newKey())

	if !isInvalidSignature(errors) {
		t.Errorf("expected the invalid signature error, got %v", errors)
	}
	if _, isCached := cache.Cache["stark-public-key"]; isCached {
		t.Errorf("a list without a usable key should discard the cached key")
	}
}

func TestPublicKeyFetchFailuresAreTypedErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server error", 500, "{}", "internalServerError"},
		{"400 without errors list", 400, "{}", "unknownError"},
		{"200 without publicKeys", 200, "{}", "unknownError"},
		{"200 with non-JSON body", 200, "not json", "inputError"},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			stub := stubPublicKeys(t)
			stub.status = c.status
			stub.body = []byte(c.body)

			errors := verifyWith(newKey())

			if len(errors) != 1 || errors[0].Code != c.code {
				t.Errorf("expected %s, got %v", c.code, errors)
			}
			if len(stub.queries) != 1 {
				t.Errorf("expected exactly 1 request, got %d", len(stub.queries))
			}
		})
	}
}

func TestFailedFetchKeepsTheCachedKey(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		failure error
	}{
		{"status 500", 500, "{}", nil},
		{"transport error", 0, "", errors.New("connection reset")},
		{"status 200 with empty object", 200, "{}", nil},
	}

	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			stub := stubPublicKeys(t)
			stub.status = c.status
			stub.body = []byte(c.body)
			stub.failure = c.failure
			cached := newKey().PublicKey()
			cache.Cache["stark-public-key"] = cached

			errors := verifyWith(newKey())

			if len(errors) != 1 || errors[0].Code == "invalidSignatureError" {
				t.Errorf("expected a typed fetch error, got %v", errors)
			}
			kept, isCached := cache.Cache["stark-public-key"].(publickey.PublicKey)
			if !isCached || kept.ToPem() != cached.ToPem() {
				t.Errorf("a transport or contract error should keep the cached key")
			}
		})
	}
}

const derContent = "{\"event\": {\"id\": \"1\"}}"

const derKeyPem = "\n-----BEGIN PUBLIC KEY-----\nMFYwEAYHKoZIzj0CAQYFK4EEAAoDQgAEtC0tn1j4u57413grGOs7xzBuR2jExDV/\nMi/+C7SlvqVJzq40LuyimchdOqB2zn65KFBvsU6o07p+UD2unk7sPQ==\n-----END PUBLIC KEY-----\n"

// Signatures of derContent by derKeyPem: derValid and derHighS verify; the others carry a defect the library silently
// tolerates: derPaddedS has a needless leading zero in s, derLongLength writes the sequence length in long form.
const (
	derValid         = "MEUCIQCByJr2/iveZUIdiv1Z5tMnVczIUmCvC7D0UVcRU3JiegIgb3gG/Sz4BJXnr6dEkJCEtL5zehqS9kdlKtHi3TSIlzQ="
	derHighS         = "MEYCIQCByJr2/iveZUIdiv1Z5tMnVczIUmCvC7D0UVcRU3JiegIhAJCH+QLTB/tqGFBYu29ve0n8O2LMHFJY1pUAe6+braoN"
	derTrailing      = "MEUCIQCByJr2/iveZUIdiv1Z5tMnVczIUmCvC7D0UVcRU3JiegIgb3gG/Sz4BJXnr6dEkJCEtL5zehqS9kdlKtHi3TSIlzQFAA=="
	derExtraInside   = "MEgCIQCByJr2/iveZUIdiv1Z5tMnVczIUmCvC7D0UVcRU3JiegIgb3gG/Sz4BJXnr6dEkJCEtL5zehqS9kdlKtHi3TSIlzQCAQE="
	derThreeIntegers = "MAkCAQECAQECAQE="
	derTrailingNull  = "MAYCAQECAQEFAA=="
	derPaddedS       = "MEYCIQCByJr2/iveZUIdiv1Z5tMnVczIUmCvC7D0UVcRU3JiegIhAG94Bv0s+ASV56+nRJCQhLS+c3oakvZHZSrR4t00iJc0"
	derLongLength    = "MIFFAiEAgcia9v4r3mVCHYr9WebTJ1XMyFJgrwuw9FFXEVNyYnoCIG94Bv0s+ASV56+nRJCQhLS+c3oakvZHZSrR4t00iJc0"
)

func TestDerWithExtraContentIsRejectedWithoutRequest(t *testing.T) {
	signatures := map[string]string{
		"bytes after the sequence":    derTrailing,
		"element inside the sequence": derExtraInside,
		"three integers":              derThreeIntegers,
		"two integers and a null":     derTrailingNull,
		"zero-padded s":               derPaddedS,
		"long-form sequence length":   derLongLength,
		"space after the base64":      derValid + " ",
	}
	for name, signature := range signatures {
		for _, isCacheWarm := range []bool{false, true} {
			name, signature, isCacheWarm := name, signature, isCacheWarm
			if isCacheWarm {
				name += " with a warm cache"
			}
			t.Run(name, func(t *testing.T) {
				stub := stubPems(t, derKeyPem)
				if isCacheWarm {
					cache.Cache["stark-public-key"] = publickey.FromPem(derKeyPem)
				}

				errors := verifyContent(derContent, signature)

				if !isInvalidSignature(errors) || errors[0].Message != "The provided signature is not valid" {
					t.Errorf("expected the malformed signature error, got %v", errors)
				}
				if len(stub.queries) != 0 {
					t.Errorf("expected no request, got %d", len(stub.queries))
				}
			})
		}
	}
}

// Guard: canonical DER, with the high bit set in s (the low-s form is not required), is accepted.
func TestCanonicalDerIsAcceptedWithOneRequest(t *testing.T) {
	signatures := map[string]string{"low s": derValid, "high s": derHighS}
	for name, signature := range signatures {
		signature := signature
		t.Run(name, func(t *testing.T) {
			stub := stubPems(t, derKeyPem)

			errors := verifyContent(derContent, signature)

			if errors != nil || len(stub.queries) != 1 {
				t.Errorf("expected acceptance after 1 request, got %v and %d requests", errors, len(stub.queries))
			}
		})
	}
}

// Guard: what the library signs is canonical, whatever the size of r and s.
func TestSignaturesGeneratedByTheLibraryStillVerify(t *testing.T) {
	stub := stubPems(t)
	highBitCount := 0
	for i := 0; i < 50; i++ {
		signer := newKey()
		content := "{\"event\": {\"id\": \"" + signer.PublicKey().ToPem() + "\"}}"
		signature := ecdsa.Sign(content, &signer)
		if signature.R.Bit(255) == 1 || signature.S.Bit(255) == 1 {
			highBitCount++
		}
		cache.Cache["stark-public-key"] = signer.PublicKey()

		if errors := verifyContent(content, signature.ToBase64()); errors != nil {
			t.Fatalf("signature %d rejected: %v", i, errors)
		}
	}
	if highBitCount == 0 {
		t.Errorf("expected at least one signature with a high bit in r or s")
	}
	if len(stub.queries) != 0 {
		t.Errorf("expected no request, got %d", len(stub.queries))
	}
}

// Guard: a short but canonical signature is not a structural error: it costs one request and does not match.
func TestShortCanonicalSignatureIsNotRejectedStructurally(t *testing.T) {
	stub := stubPems(t, derKeyPem)
	signature := Signature.New(*big.NewInt(1), *big.NewInt(1)).ToBase64()

	errors := verifyContent(derContent, signature)

	if !isInvalidSignature(errors) || errors[0].Message != "The provided signature and content do not match the public key" {
		t.Errorf("expected the mismatch error, got %v", errors)
	}
	if len(stub.queries) != 1 {
		t.Errorf("expected 1 request, got %d", len(stub.queries))
	}
}
