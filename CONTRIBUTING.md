# Contributing

Read [DESIGN.md](DESIGN.md) first: it is the plan, including what is out of
scope and the behaviour that must not change.

- Go 1.24 or newer, standard library only.
- `go vet ./... && go test ./...` must pass. Every bug fix gets a test.
- Tests use the fake Kiwix server in `app_test.go`, never the real one.
- `scripts/smoke.sh linux-x86_64` runs the real reader with a tiny download.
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
3. Check that the draft includes the reader's source file, then publish it.
