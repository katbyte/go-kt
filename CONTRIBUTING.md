# Contributing

Run `make check-all` before sending a change. It builds the code, runs the tests and runs the lints.

## Releases

- Changes collect under "Unreleased" at the top of `CHANGELOG.md`.
- A version is tagged when a batch is worth upgrading for, not for each change.
- Breaking changes are grouped into one release where they can be, not shipped one per release.
- The tag must be signed (`git tag -s`); the release refuses one that is not.
