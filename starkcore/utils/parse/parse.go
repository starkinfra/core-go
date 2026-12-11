package parse

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/curve"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/ecdsa"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/publickey"
	Signature "github.com/starkbank/ecdsa-go/v2/ellipticcurve/signature"
	"github.com/starkinfra/core-go/starkcore/error"
	Error "github.com/starkinfra/core-go/starkcore/error"
	"github.com/starkinfra/core-go/starkcore/user/user"
	"github.com/starkinfra/core-go/starkcore/utils/cache"
	"github.com/starkinfra/core-go/starkcore/utils/rest"
	"sync"
)

var publicKeyCacheLock sync.RWMutex

func ParseAndVerify(content string, signature string, sdkVersion string, apiVersion string, language string, timeout int, host string, user user.User, key string) (interface{}, Error.StarkErrors) {
	jsonParse := map[string]interface{}{}
	verifiedContent, err := Verify(content, signature, sdkVersion, apiVersion, language, timeout, host, user)
	if err.Errors != nil {
		return nil, err
	}
	if key != "" {
		for _, value := range jsonParse {
			jsonParse[key] = value
		}
	}
	return verifiedContent, Error.StarkErrors{}
}

func Verify(content string, signature string, sdkVersion string, apiVersion string, language string, timeout int, host string, user user.User) (interface{}, Error.StarkErrors) {
	signatureFromBase64, isSignatureParsed := parseSignature(signature)
	if !isSignatureParsed {
		return nil, error.InvalidSignatureError("The provided signature is not valid")
	}

	cachedKey, isCached := cachedPublicKey()
	if isCached && isSignatureValid(content, signatureFromBase64, cachedKey) {
		return content, Error.StarkErrors{}
	}

	isValid, err := isValidWithFetchedKeys(content, signatureFromBase64, sdkVersion, host, apiVersion, language, timeout, user)
	if err.Errors != nil {
		return nil, err
	}
	if isValid {
		return content, Error.StarkErrors{}
	}

	return nil, error.InvalidSignatureError("The provided signature and content do not match the public key")
}

// ecdsa-go v2.1.0 has no error-returning parser: FromDer panics on a malformed signature, which comes from the request.
// It also drops extra elements and trailing bytes, so only a signature that re-encodes to the very bytes received is accepted.
func parseSignature(signature string) (parsed Signature.Signature, isParsed bool) {
	defer func() {
		if recover() != nil {
			isParsed = false
		}
	}()
	der, decodeError := base64.StdEncoding.DecodeString(signature)
	if decodeError != nil {
		return Signature.Signature{}, false
	}
	parsed = Signature.FromDer(der)
	return parsed, bytes.Equal(parsed.ToDer(), der)
}

func isValidWithFetchedKeys(content string, signature Signature.Signature, sdkVersion, host, apiVersion string, language string, timeout int, user user.User) (bool, Error.StarkErrors) {
	pems, err := fetchPublicKeyPems(sdkVersion, host, apiVersion, language, timeout, user)
	if err.Errors != nil {
		return false, err
	}
	return isAnySignatureValid(content, signature, pems), Error.StarkErrors{}
}

// Keys are parsed lazily, so a key after the match is never parsed. The first usable key is cached; none usable discards it.
func isAnySignatureValid(content string, signature Signature.Signature, pems []string) bool {
	isNewestCached := false
	for _, pem := range pems {
		publicKey, isParsed := parsePublicKey(pem)
		if !isParsed {
			continue
		}
		if !isNewestCached {
			cacheNewestPublicKey(publicKey)
			isNewestCached = true
		}
		if isSignatureValid(content, signature, publicKey) {
			return true
		}
	}
	if !isNewestCached {
		discardCachedPublicKey()
	}
	return false
}

func isSignatureValid(content string, signature Signature.Signature, publicKey publickey.PublicKey) bool {
	return ecdsa.Verify(content, signature, &publicKey)
}

// ecdsa-go v2.1.0 panics on a PEM it cannot read: skip it so one bad key never blocks the others.
func parsePublicKey(pem string) (parsed publickey.PublicKey, isParsed bool) {
	defer func() {
		if recover() != nil {
			isParsed = false
		}
	}()
	publicKey := publickey.FromPem(pem)
	if publicKey.Curve.Name != curve.Secp256k1.Name {
		return publickey.PublicKey{}, false
	}
	return publicKey, true
}

func fetchPublicKeyPems(sdkVersion, host, apiVersion string, language string, timeout int, user user.User) ([]string, Error.StarkErrors) {
	data := map[string]interface{}{}

	pem, err := rest.GetRaw(
		sdkVersion,
		host,
		apiVersion,
		language,
		timeout,
		"/public-key",
		user,
		map[string]interface{}{"limit": 10},
		"",
		true,
	)
	if err.Errors != nil {
		return nil, err
	}

	// A 400 without an "errors" list comes back from the request as an empty response, not as an error.
	if pem.Status == 0 {
		return nil, Error.UnknownError("GET /public-key returned an empty response")
	}

	unmarshalError := json.Unmarshal(pem.Content, &data)
	if unmarshalError != nil {
		return nil, Error.InputError(string(pem.Content))
	}

	pems := []string{}
	items, isList := data["publicKeys"].([]interface{})
	if !isList {
		return nil, Error.UnknownError("The public key response has no publicKeys list")
	}
	for _, item := range items {
		entry, isObject := item.(map[string]interface{})
		if !isObject {
			continue
		}
		content, isString := entry["content"].(string)
		if !isString {
			continue
		}
		pems = append(pems, content)
	}
	return pems, Error.StarkErrors{}
}

func cachedPublicKey() (publickey.PublicKey, bool) {
	publicKeyCacheLock.RLock()
	defer publicKeyCacheLock.RUnlock()
	publicKey, cached := cache.Cache["stark-public-key"].(publickey.PublicKey)
	return publicKey, cached
}

func discardCachedPublicKey() {
	publicKeyCacheLock.Lock()
	defer publicKeyCacheLock.Unlock()
	delete(cache.Cache, "stark-public-key")
}

func cacheNewestPublicKey(publicKey publickey.PublicKey) {
	publicKeyCacheLock.Lock()
	defer publicKeyCacheLock.Unlock()
	cache.Cache["stark-public-key"] = publicKey
}
