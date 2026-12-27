# ReadyShelf master design

This is the plan of record. Work follows it phase by phase. If a decision needs
to change, change this file in the same commit and add a line to the
[decision log](#decision-log).

## Purpose

Help a household keep useful information available when online services fail,
for example after a cyber attack. ReadyShelf downloads Wikipedia, maps and
emergency references while the internet works, and opens them when it does not.

The guidance we follow is from the Canadian Centre for Cyber Security:

- [Digital disruption checklist](https://www.cyber.gc.ca/en/guidance/digital-disruption-checklist) (2026-12-15)
- [Preparing for a digital disruption, ITSAP.10.009](https://www.cyber.gc.ca/en/guidance/preparing-digital-disruption-itsap10009) (December 2026)

## Principles

1. **Offline first.** Everything except downloading and checking for updates
   works with no internet. Being offline is normal, never an error screen.
2. **The user decides.** Nothing is downloaded, updated or deleted without a
   clear yes. ReadyShelf checks for updates at launch and only offers them.
3. **Never lose a working copy.** An old file is deleted only after its
   replacement has been verified.
4. **For people who are not technical.** Plain language, sizes shown before
   downloads, no jargon.
5. **Private.** No accounts, analytics or tracking. Network requests go only to
   Kiwix, its mirrors, and the official checklist address.
6. **Honest about sources.** Say who wrote a resource and which country it is
   for. Never imply endorsement by a government, Kiwix or Wikimedia.

## Requirements

| # | Requirement | Phase |
|---|---|---|
| R1 | Choose one or more Wikipedia languages and an edition | 1 |
| R2 | Offer updates at launch: update, not now, skip this version | 1 |
| R3 | Offer other emergency resources during setup | 1 |
| R4 | Optional offline map of the world, chosen during setup; otherwise one area | 1 |
| R5 | Canadian checklist summary, official PDF, printable household plan | 1 |
| R6 | Runs on Windows, macOS and Linux | 2 |
| R7 | Runs on a Raspberry Pi and serves the home network | 2 |
| R8 | Usable without a terminal | 3 |
| R9 | Simple installation, reader included | 4 |
| R10 | Public open source project on GitHub | 5 |

**Out of scope:** updating single articles, editing, article history, phone apps
(phones can read over the home network), background or automatic updates,
storing passwords or personal records (other than the
hash of the password that protects management from other devices), and app languages other than English.
Wikipedia and other content can be in any language Kiwix offers.

## Architecture

    ReadyShelf (one Go program, standard library only)
      catalog.go    Kiwix catalog: what exists, sizes, versions
      download.go   mirrors, resume, SHA-256 verification
      library.go    library.json, locking, replacing and deleting files
      server.go     runs kiwix-serve on a private port; restarts it on changes
      web.go        pages on port 8090; pages.go holds pages and forms
      auth.go       who may change the library; Host, Origin and token checks
      proxy.go      downloaded content, read only, on port 8091
      jobs.go       downloads and checks started from the pages
      web/          page templates, one stylesheet, one small script
      setup.go      first-run questions
      resources.go  curated emergency list
      checklist.go  advice summary, official PDF, household plan (plan.html)
      main.go       commands and launch flow
            |
            +-- kiwix-serve (separate Kiwix program) reads the ZIM files

**Data sources**

- Catalog: `https://opds.library.kiwix.org/catalog/v2/entries?count=-1`
- Per file: its URL plus `.meta4` gives the size, SHA-256 and mirrors.
- A file's identity is catalog name plus edition. Its version is the date in the
  file name; a later date is newer.

**Library folder** (default `~/ReadyShelf`): the ZIM files, `library.json`,
`.part` files for unfinished downloads, `.lock`, `admin.json` (password hash), the checklist PDF and the plan.

**Behaviour that must not regress**

- Downloads go to `.part`, resume by range request, and are renamed only after
  the checksum matches. HTTPS only.
- File names from the network must match a strict pattern before use as paths.
- Only one process changes the library at a time.
- Chosen downloads that were interrupted are remembered and offered at launch.
- On Windows an open file cannot be deleted: record it as obsolete, retry, and
  clean up later.
- Bookmarks keep working after an update (`--nodatealiases`).
- Reading is limited to this computer unless the user chooses `--lan`.
- Changes from the pages need this computer or the password, and our own
  Host, Origin and token. Content never shares a web origin with the pages.
- Downloads and removals ask for confirmation; GET requests change nothing.

## Phases

A phase is finished when every exit item is checked. Do not start the next
phase's features early.

### Phase 1: Command-line core

- [x] Languages, editions, resources, world or area map, checklist and plan
- [x] Resume, verification, mirror fallback, free-space check
- [x] Update prompt at launch; a real update tested while the library was open
- [x] Automated tests; builds for Windows, macOS, Linux and Raspberry Pi
- [x] A real offline map opens and displays in the reader (Malta map,
      `kiwix-serve` 3.5.0 and 4.0.0, no internet requests)
- [ ] *(deferred)* The owner has run setup, reading offline, update and remove
      on their own computer and confirms it works. The owner has no computer
      yet; development continues and this is tested later.

### GitHub

The code is at https://github.com/zamays/readyshelf. The owner asked for it to
be uploaded on 2026-12-27, before the local test. Releases still wait for the
owner. Items marked **(GitHub)** need its automated checks.

### Phase 2: Proven on every system

- [x] **(GitHub)** Tests pass in CI on Linux, Windows and macOS
- [ ] Full cycle (setup, read offline, update, remove) run on Windows, macOS and
      a real Raspberry Pi. Automate what CI can; list the rest as manual checks.
      Done on 2026-12-27 by the live test on Windows, both Macs, Linux x86_64
      and Linux ARM64 (setup questions are covered by unit tests only). A real
      Pi is still to do: [docs/TESTING.md](docs/TESTING.md).
- [ ] *(deferred, needs hardware)* Pi: starts at boot, reachable by phone over
      the home network, survives power loss during a download
- [x] `readyshelf verify`: re-check installed files against the checksum saved
      at install, and offer to repair
- [x] Low-space option: delete the old file first, only after a clear warning
- [x] Clear message when a drive cannot hold files over 4 GB (FAT32). Tested
      with a simulated drive, not a real one.
- [x] Oldest `kiwix-serve` that shows maps is 3.4.0 (3.3.0 and 3.2.0 cannot);
      warn when older

### Phase 3: Browser interface

ReadyShelf serves its own pages, so one interface works on every system and on a
Pi without a screen. No separate desktop toolkit.

- [x] Home page: installed items, search (one item at a time; maps have their
      own search), update notices, checklist and plan
- [x] Setup, add and remove pages with sizes, free space and live progress
      (also: check files for damage and repair)
- [x] `kiwix-serve` runs on a private port behind ReadyShelf; pages and content
      are on one host, with content on its own port (8091)
- [x] No external fonts, scripts or images; works with the internet off
- [x] Keyboard and screen-reader accessible; usable on a phone. Built with
      standard controls; checked with axe (no violations, light and dark) and
      an emulated phone.
- [ ] *(deferred)* Tried on a real phone and with a real screen reader

Security, required before any page can change the library:

- [x] Changes are allowed only from the same computer by default. Other devices
      can read only.
- [x] Managing a Pi from another device needs a password set on the Pi
      (`readyshelf password`). The home network is not encrypted.
- [x] Reject requests with an unexpected Host or Origin, and require a token for
      every change
- [x] ReadyShelf's pages are protected from scripts inside downloaded content,
      which is served from a separate web origin

Checked on 2026-12-27 on Linux x86_64 with `kiwix-serve` 4.0.0 and Chromium: a
script on a content page could not read, frame or change ReadyShelf's pages,
also with the content security policy switched off; the Andorra map and search
displayed; stopping and re-offering a download worked; no outside requests.

### Phase 4: Installers

- [x] Windows installer, macOS app, Linux packages, Raspberry Pi package.
      CI installs and uses each one (32-bit Pi under emulation).
- [ ] *(deferred, needs hardware or a person)* Installed by double-click on a
      real Windows PC, Mac and Raspberry Pi, including the unsigned warnings
- [x] Reader included, meeting the terms of Kiwix's GPL licence: licence text
      and notice in every package, and `packaging/sources.sh` collects the
      source to publish beside them. The list of sources was worked out from
      the binaries; it has had no legal review.
- [x] **(GitHub)** Release builds from CI with checksums. A `v*` tag prepares a
      draft release; only the owner publishes. No tag has been made yet.
- [x] Decide on code signing: unsigned for now (owner, 2026-12-27). Windows and
      macOS warn when the app is opened. Look again before the public release.

### Phase 5: Public release (current)

- [x] User guide ([docs/GUIDE.md](docs/GUIDE.md)), contributor guide
      (CONTRIBUTING.md) and security contact (SECURITY.md)
- [ ] The owner turns on "Private vulnerability reporting" on GitHub, which
      SECURITY.md relies on
- [ ] Version 1.0 released. The version number is set; the owner publishes.
- [ ] Ask Kiwix to confirm the reader's source list is complete
      ([docs/ASK-KIWIX.md](docs/ASK-KIWIX.md))
- [x] Review every suggested resource: working, current, correctly described.
      On 2026-12-27 all 16 (with the world map) were in the catalog, had a
      checksum and started downloading (`scripts/check-resources.sh`). Five
      were opened and read; the others were checked by catalog entry only.
      Oldest: MedlinePlus (2025-01) and the document collections (2024-2025),
      whose documents can be decades old. No medical review of the content.
- [x] Look for official Canadian resources to include, with permission to share.
      None are in the Kiwix catalog. Canada.ca allows non-commercial copying but
      not changes, and refuses automated downloads, so ReadyShelf links to the
      official guides and bundles none.
- [x] Final name check and licence confirmation by the owner: keep
      "ReadyShelf"; MIT (2026-12-27). No trademark database was searched.

## Working rules

- The live test (`scripts/smoke.sh`) may use the real Kiwix servers, only with
  files under 1 MB plus the reader program.

- English for code, documentation and the app.
- Go standard library only, unless this document records why not.
- Every change passes `go vet ./...` and `go test ./...`. Every bug fix gets a
  test.
- Tests use the fake Kiwix server in `app_test.go`, never the real one. For live
  checks use tiny files, such as Cree Wikipedia (`cr`, 0.2 MB).
- Report honestly what was tested on real hardware and what was not.
- One commit per exit item where practical. Update the checkboxes in it.
- At the end of each phase, stop and give the owner a short list of things to try.

## Risks

| Risk | Response |
|---|---|
| Kiwix changes its catalog or stops hosting | Installed files keep working; catalog code stays in one file |
| Full downloads are very large | Default to editions without images; resume; show sizes first |
| Medical or safety content is wrong or foreign | Name source and country; reference only, not professional care |
| Government guidance changes | Link to originals; review the summary every release |
| Other devices misuse the home network option | Off by default; read only; Phase 3 security items |

## Open questions for the owner

1. Which Raspberry Pi model and drive will be used for testing?

## Decision log

| Date | Decision | Reason |
|---|---|---|
| 2026-12-27 | Use Kiwix files and reader instead of processing Wikipedia dumps | Already rendered, compressed and searchable |
| 2026-12-27 | Independent app, not a Kiwix feature | Owner wants control |
| 2026-12-27 | Check at launch, never update automatically | Owner's choice |
| 2026-12-27 | Go instead of Rust | No ZIM library needed; one file per system, easy Pi builds |
| 2026-12-27 | Offer a world map in setup | Owner's choice |
| 2026-12-27 | Link to the Canada.ca kit list instead of downloading it | The site refuses automated downloads |
| 2026-12-27 | English only for development and the app | Owner's choice |
| 2026-12-27 | Upload the code before the owner's local test; releases wait | Owner's choice, replacing an earlier plan to wait |
| 2026-12-27 | Continue without the owner's local test | Owner has no computer yet |
| 2026-12-27 | Live test on GitHub's Windows, macOS and Linux machines | Stands in for owner hardware as far as it can |
| 2026-12-27 | Require kiwix-serve 3.4.0 for maps, warn only | Older versions still show articles |
| 2026-12-27 | Serve downloaded content on a second port (8091) | Browsers then stop scripts in content reading or using the pages that change the library; one shared address cannot |
| 2026-12-27 | The browser replaces the launch questions in the terminal | Usable without a terminal; `setup`, `update` and the other commands remain |
| 2026-12-27 | Require Go 1.24 | Standard library password hashing |
| 2026-12-27 | Save only a salted hash of the management password | Phase 3 requires a password; no other passwords are ever stored |
| 2026-12-27 | Ship Kiwix's official 4.0.0 reader, unchanged, pinned by checksum | No need to build it; same program the live test uses |
| 2026-12-27 | Publish the reader's source beside the installers | The simplest way to meet the GPL |
| 2026-12-27 | Close button on the home page; no console or Dock window on Mac and Linux | Usable without a terminal |
| 2026-12-27 | Installers stay unsigned for now | Owner's choice; certificates cost money |
| 2026-12-27 | Link to Canadian official guides; do not bundle them | Stays current and within their terms |
| 2026-12-27 | Keep the name ReadyShelf and the MIT licence | Owner's choice |
