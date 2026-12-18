# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/)
and this project adheres to the following versioning pattern:

Given a version number MAJOR.MINOR.PATCH, increment:

- MAJOR version when the **API** version is incremented. This may include backwards incompatible changes;
- MINOR version when **breaking changes** are introduced OR **new functionalities** are added in a backwards compatible manner;
- PATCH version when backwards compatible bug **fixes** are implemented.


## [Unreleased]

## [1.5.0] - 2026-12-18
### Changed
- starkbank-ecdsa to v3.0.0
- GetPrivateKey in user.User (Project, Organization and PublicUser) now returns *privatekey.PrivateKey from github.com/starkbank/ecdsa-go/v3; code that handles it with ecdsa-go/v2 types must import /v3

## [1.4.0] - 2026-12-14
### Changed
- signature verification tries the cached public key first, then fetches up to 10 keys (limit=10) once per verification and tries each of them. Only the first usable key is cached, so a key the API no longer lists is rejected unless it is the cached one. The cache is discarded when the API lists no key or no usable key
### Fixed
- panic when the signature is empty or malformed: it is now an invalid signature error, without any request
- a signature with bytes after the DER sequence, an extra element in it or non-canonical DER (a needless leading zero in an integer, a sequence length in long form) is an invalid signature error before any request, instead of being accepted or costing a request. Base64 with invalid characters or with garbage after the complete data (line breaks, which the decoder ignores, are the exception) is also an invalid signature error, without any request
- "concurrent map" crash when signatures are verified in parallel: the public key cache is now guarded by a lock
- public keys that cannot be read or that use another curve are skipped instead of failing the verification
- public key HTTP errors, responses without a key list and an empty key list no longer panic: they are returned as errors

## [1.3.0] - 2026-11-24
### Added
- PatchMulti function, the PATCH counterpart of PostMulti, to update several resources in one request

## [1.2.0] - 2026-10-15
### Added
- plural of resource names ending in "ch", "sh" or "x", which now take "es" (speech becomes speeches)

## [1.1.0] - 2026-05-04
### Changed
- starkbank-ecdsa to v2.1.0

## [1.0.0] - 2025-10-02
### Changed
- getStream method to return separate error channel
### Removed
- panics from code

## [0.2.3] - 2024-07-15
### Added
- raw http methods

## [0.2.2] - 2024-05-24
### Fixed
- getContent return data

## [0.2.1] - 2023-09-13
### Fixed
- request handle error

## [0.2.0] - 2023-05-15
### Added
- PostRaw method

## [0.1.0] - 2023-02-07
### Added
- request method to support starksign requests

## [0.0.1] - 2023-01-26
### Added
- starkcore API basic functionalities for starkbank, starkinfra and starksign
