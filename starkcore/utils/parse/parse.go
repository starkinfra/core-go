package parse

import (
	"encoding/json"
	"fmt"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/ecdsa"
	"github.com/starkbank/ecdsa-go/v2/ellipticcurve/publickey"
	Signature "github.com/starkbank/ecdsa-go/v2/ellipticcurve/signature"
	"github.com/starkinfra/core-go/starkcore/error"
	"github.com/starkinfra/core-go/starkcore/user/user"
	"github.com/starkinfra/core-go/starkcore/utils/cache"
	"github.com/starkinfra/core-go/starkcore/utils/rest"
	Error "github.com/starkinfra/core-go/starkcore/error"
)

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
	signatureFromBase64 := Signature.FromBase64(signature)
	if signatureFromBase64.ToBase64() == "" {
		return nil, error.InvalidSignatureError("The provided signature is not valid")
	}

	publicKeys, err := getPublicKeys(
		sdkVersion,
		host,
		apiVersion,
		language,
		timeout,
		user,
		false,
	)
	if err.Errors != nil {
		return nil, err
	}

	if isAnySignatureValid(content, signatureFromBase64, publicKeys) {
		return content, Error.StarkErrors{}
	}

	publicKeys, err = getPublicKeys(
		sdkVersion,
		host,
		apiVersion,
		language,
		timeout,
		user,
		true,
	)
	if err.Errors != nil {
		return nil, err
	}

	if isAnySignatureValid(content, signatureFromBase64, publicKeys) {
		return content, Error.StarkErrors{}
	}

	return nil, error.InvalidSignatureError("The provided signature and content do not match the public key")
}

func isAnySignatureValid(content string, signature Signature.Signature, publicKeys []publickey.PublicKey) bool {
	for _, publicKey := range publicKeys {
		if isSignatureValid(content, signature, publicKey) {
			return true
		}
	}
	return false
}

func isSignatureValid(content string, signature Signature.Signature, publicKey publickey.PublicKey) bool {
	if ecdsa.Verify(content, signature, &publicKey) {
		return true
	}
	return false
}

func getPublicKey(sdkVersion, host, apiVersion string, language string, timeout int, user user.User, refresh bool) (interface{}, Error.StarkErrors) {
	publicKeys, err := getPublicKeys(sdkVersion, host, apiVersion, language, timeout, user, refresh)
	if err.Errors != nil || len(publicKeys) == 0 {
		return nil, err
	}
	return publicKeys[0], Error.StarkErrors{}
}

func getPublicKeys(sdkVersion, host, apiVersion string, language string, timeout int, user user.User, refresh bool) ([]publickey.PublicKey, Error.StarkErrors) {
	mapPem := make(map[string]interface{})
	data := map[string]interface{}{}

	publicKeys, cached := cache.Cache["stark-public-keys"].([]publickey.PublicKey)
	if cached && refresh == false {
		return publicKeys, Error.StarkErrors{}
	}
	// A key set in cache.Cache["stark-public-key"] by a caller (pre-warmed or pinned) is still honored.
	if publicKey, cached := cache.Cache["stark-public-key"].(publickey.PublicKey); cached && refresh == false {
		return []publickey.PublicKey{publicKey}, Error.StarkErrors{}
	}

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

	unmarshalError := json.Unmarshal(pem.Content, &data)
	if unmarshalError != nil {
		return nil, Error.InputError(string(pem.Content))
	}

	json.Unmarshal([]byte(fmt.Sprintf("%v", data["cursor"])), &mapPem)
	publicKeys = []publickey.PublicKey{}
	items, _ := data["publicKeys"].([]interface{})
	for _, item := range items {
		content := fmt.Sprintf("%v", item.(map[string]interface{})["content"])
		publicKeys = append(publicKeys, publickey.FromPem(content))
	}
	cache.Cache["stark-public-keys"] = publicKeys
	delete(cache.Cache, "stark-public-key")
	if len(publicKeys) > 0 {
		cache.Cache["stark-public-key"] = publicKeys[0]
	}
	return publicKeys, Error.StarkErrors{}
}
