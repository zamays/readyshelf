# Contributing

- Go 1.24 or newer, standard library only.
- `go vet ./... && go test ./...` must pass. Every bug fix gets a test.
- Tests use the fake Kiwix server in `app_test.go`, never the real one.
- `scripts/smoke.sh linux-x86_64` runs the real reader with a tiny download.
- The Mac's menu bar icon is `packaging/menubar.m`, built by
  `packaging/build.sh macos`. Without it, as with `go run`, there is no icon.
- After changing `packaging/readyshelf.ico` or `readyshelf.manifest`, run
  `go run ./tools/winresource`.
- English for code, documentation and the app. Write for people who are not
  technical.

## Suggesting a resource
Add it to [resources.go](resources.go). It must be in the Kiwix catalog. Prefer
official or widely reviewed sources, Canadian and French-language ones
especially. Say which country it is for, and whether it is unofficial. Then run
`scripts/check-resources.sh`.

## Releasing
1. Run the **Live test** and **Resources** workflows.
2. Push a tag such as `v1.0.0`. The **Installers** workflow builds everything
   and prepares a draft release.
3. Check that the draft includes the reader's source file.
4. For a test version, tick **Set as a pre-release**. ReadyShelf offers full
   releases to everyone, and pre-releases only to people who opted in (or to
   everyone while there is no full release yet).
5. Before publishing, sign it, so that **Update now** accepts it:

       go run ./tools/signrelease sign v1.0.0

   It downloads the draft's files, checks them against `SHA256SUMS`, shows the
   files and the commit, asks for the passphrase and uploads `SHA256SUMS.sig`.
   It needs `gh`, signed in. Unsigned releases still work: people download them
   by hand. Never change a file after signing without signing again.

   Once, before the first release with the button:
   `go run ./tools/signrelease keygen`, then commit `releasekeys.txt`. Keep the
   private keys off GitHub and keep the spare somewhere else. To replace a key,
   release a version that lists the new one, signed with a key the old
   versions know.
6. Publish it. Never move the tag of a published release: release a new version.
