Read DESIGN.md first. It is the plan of record: work on the current phase only,
follow its working rules, and update its checkboxes and decision log with your
changes.

- Test: `go vet ./... && go test ./...`
- Live checks need `kiwix-serve` (`apt install kiwix-tools`) and access to
  `opds.library.kiwix.org`, `lb.download.kiwix.org`, `mirror.download.kiwix.org`
  and `dumps.wikimedia.org`. Use a temporary `--dir`.
