package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/curve"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/ecdsa"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/privatekey"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/publickey"
	Error "github.com/starkinfra/core-go/starkcore/error"
	"github.com/starkinfra/core-go/starkcore/utils/cache"
	"github.com/starkinfra/core-go/starkcore/utils/hosts"
	"github.com/starkinfra/core-go/starkcore/utils/parse"
	"github.com/starkinfra/core-go/tests/utils"
	User "github.com/starkinfra/core-go/tests/utils/user"
)

const publicKeysContent = "{\"event\": {}}"

func newKey() privatekey.PrivateKey {
	return privatekey.New(curve.Secp256k1)
}

type stubTransport struct {
	body    []byte
	queries []string
}

func (s *stubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.queries = append(s.queries, req.URL.RawQuery)
	return &http.Response{
		StatusCode: 200,
		Body:       io.NopCloser(bytes.NewReader(s.body)),
		Header:     http.Header{},
		Request:    req,
	}, nil
}

// The public key request is answered by a stub transport, so no case here touches the network.
func stubPublicKeys(t *testing.T, privateKeys ...privatekey.PrivateKey) *stubTransport {
	items := []map[string]string{}
	for _, privateKey := range privateKeys {
		items = append(items, map[string]string{"content": privateKey.PublicKey().ToPem()})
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

func verifyWith(signer privatekey.PrivateKey) []Error.StarkError {
	signature := ecdsa.Sign(publicKeysContent, &signer).ToBase64()
	_, err := parse.Verify(publicKeysContent, signature, utils.SdkVersion, utils.ApiVersion, utils.Language, utils.Timeout, hosts.Infra, User.ExampleProjectBank)
	return err.Errors
}

func TestSignatureFromSecondKeyIsAccepted(t *testing.T) {
	second := newKey()
	stub := stubPublicKeys(t, newKey(), second)

	errors := verifyWith(second)

	if errors != nil {
		t.Errorf("signature from the second key rejected: %v", errors)
	}
	if len(stub.queries) != 1 {
		t.Errorf("expected 1 request, got %d", len(stub.queries))
	}
}

func TestStaleCacheIsRefetchedAndReplaced(t *testing.T) {
	newest := newKey()
	signer := newKey()
	stub := stubPublicKeys(t, newest, signer)
	cache.Cache["stark-public-key"] = newKey().PublicKey()

	errors := verifyWith(signer)

	if errors != nil {
		t.Errorf("signature rejected after the refetch: %v", errors)
	}
	if len(stub.queries) != 1 {
		t.Errorf("expected 1 request, got %d", len(stub.queries))
	}
	if cache.Cache["stark-public-key"].(publickey.PublicKey).ToPem() != newest.PublicKey().ToPem() {
		t.Errorf("cache should hold the newest key")
	}
}

func TestOlderKeyRemovedFromTheApiIsRejected(t *testing.T) {
	newest := newKey()
	older := newKey()
	stub := stubPublicKeys(t, newest, older)
	verifyWith(older)
	stub.body, _ = json.Marshal(map[string]interface{}{"publicKeys": []map[string]string{{"content": newest.PublicKey().ToPem()}}})

	errors := verifyWith(older)

	if len(errors) != 1 || errors[0].Code != "invalidSignatureError" {
		t.Errorf("a key the API no longer lists should be rejected, got %v", errors)
	}
}

func TestOlderKeyIsCheckedAgainstAFreshList(t *testing.T) {
	older := newKey()
	stub := stubPublicKeys(t, newKey(), older)

	verifyWith(older)
	verifyWith(older)

	if len(stub.queries) != 2 {
		t.Errorf("expected 2 requests, got %d", len(stub.queries))
	}
}

func TestEmptyResponseKeepsTheCachedKey(t *testing.T) {
	stubPublicKeys(t)
	cached := newKey().PublicKey()
	cache.Cache["stark-public-key"] = cached

	verifyWith(newKey())

	if cache.Cache["stark-public-key"].(publickey.PublicKey).ToPem() != cached.ToPem() {
		t.Errorf("an empty response should keep the cached key")
	}
}

func TestKeyPinnedAfterAFetchIsUsed(t *testing.T) {
	newest := newKey()
	pinned := newKey()
	stub := stubPublicKeys(t, newest)
	verifyWith(newest)
	cache.Cache["stark-public-key"] = pinned.PublicKey()

	errors := verifyWith(pinned)

	if errors != nil {
		t.Errorf("signature from the pinned key rejected: %v", errors)
	}
	if len(stub.queries) != 1 {
		t.Errorf("expected 1 request, got %d", len(stub.queries))
	}
}

func TestNonObjectEntryIsSkipped(t *testing.T) {
	signer := newKey()
	stub := stubPublicKeys(t)
	stub.body, _ = json.Marshal(map[string]interface{}{"publicKeys": []interface{}{nil, map[string]string{"content": signer.PublicKey().ToPem()}}})

	errors := verifyWith(signer)

	if errors != nil {
		t.Errorf("a valid key after a malformed entry should verify, got %v", errors)
	}
}

func TestNoMatchRefetchesExactlyOnceAndFails(t *testing.T) {
	stub := stubPublicKeys(t, newKey(), newKey())
	cache.Cache["stark-public-key"] = newKey().PublicKey()

	errors := verifyWith(newKey())

	if len(errors) != 1 || errors[0].Code != "invalidSignatureError" || errors[0].Message != "The provided signature and content do not match the public key" {
		t.Fatalf("expected the invalid signature error, got %v", errors)
	}
	if len(stub.queries) != 1 {
		t.Errorf("expected exactly 1 refetch, got %d", len(stub.queries))
	}
}

func TestRequestAsksForTenKeys(t *testing.T) {
	stub := stubPublicKeys(t, newKey())

	verifyWith(newKey())

	if len(stub.queries) == 0 || stub.queries[0] != "limit=10" {
		t.Errorf("expected limit=10, got %v", stub.queries)
	}
}

func TestEmptyPublicKeysIsInvalidSignature(t *testing.T) {
	stub := stubPublicKeys(t)

	errors := verifyWith(newKey())

	if len(errors) != 1 || errors[0].Code != "invalidSignatureError" {
		t.Errorf("expected the invalid signature error")
	}
	if len(stub.queries) != 2 {
		t.Errorf("expected 2 requests, got %d", len(stub.queries))
	}
}

func TestFetchAlsoFillsTheSingleKeyCache(t *testing.T) {
	first := newKey()
	stubPublicKeys(t, first, newKey())

	verifyWith(newKey())

	cached, ok := cache.Cache["stark-public-key"].(publickey.PublicKey)
	if !ok || cached.ToPem() != first.PublicKey().ToPem() {
		t.Errorf("the single key cache should hold the newest key")
	}
}

func TestKeySetInTheSingleKeyCacheIsUsed(t *testing.T) {
	signer := newKey()
	stub := stubPublicKeys(t, newKey())
	cache.Cache["stark-public-key"] = signer.PublicKey()

	errors := verifyWith(signer)

	if errors != nil {
		t.Errorf("signature from the pinned key rejected: %v", errors)
	}
	if len(stub.queries) != 0 {
		t.Errorf("expected no request, got %d", len(stub.queries))
	}
}
