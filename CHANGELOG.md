# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/)
and this project adheres to the following versioning pattern:

Given a version number MAJOR.MINOR.PATCH, increment:

- MAJOR version when the **API** version is incremented. This may include backwards incompatible changes;
- MINOR version when **breaking changes** are introduced OR **new functionalities** are added in a backwards compatible manner;
- PATCH version when backwards compatible bug **fixes** are implemented.


## [Unreleased]
### Changed
- signature verification tries the cached newest Stark public key, then fetches up to 10 keys once and tries each of them. Only the newest key is cached, so a key the API no longer lists is rejected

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
