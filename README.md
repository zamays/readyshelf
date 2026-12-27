# ReadyShelf

Keep Wikipedia, maps and emergency references on your own computer, so you can
still read them when the internet is down.

ReadyShelf helps households prepare for a disruption to online services. It
runs on Windows, macOS, Linux and Raspberry Pi. It is free and open source.

> **Status: early development.** ReadyShelf is used in your web browser.
> Installers are planned.

## What it does

- Downloads Wikipedia in the languages you choose
- Offers an optional offline map of the world, or of a single country or region
- Offers other resources: first aid, water and food, repairs, emergency planning
- Opens in your web browser, with search, without the internet
- Add, update, check and remove items from the browser, on a computer or a phone
- Checks for newer versions when it starts, and **never updates without asking**
- Resumes interrupted downloads and verifies every file before using it
- Creates a blank household plan to print and fill in
- Summarises what to do before, during and after a disruption, based on Canada's
  [Digital disruption checklist](https://www.cyber.gc.ca/en/guidance/digital-disruption-checklist)
  and [guide](https://www.cyber.gc.ca/en/guidance/preparing-digital-disruption-itsap10009)

The content and the reader come from the [Kiwix](https://kiwix.org) project.

## Getting started

1. Install Kiwix's reader, `kiwix-serve` (3.4.0 or newer for maps):
   - Raspberry Pi OS, Debian, Ubuntu: `sudo apt install kiwix-tools`
   - Windows, macOS and others: download `kiwix-tools` for your system from
     [Kiwix](https://download.kiwix.org/release/kiwix-tools/) and unpack it in
     the same folder as `readyshelf`
2. Build ReadyShelf with [Go](https://go.dev/dl/) 1.24 or newer: `go build`
3. Run `./readyshelf` (Windows: `readyshelf.exe`). Your browser opens; choose
   what to download. Keep ReadyShelf running while you use it.

Then **turn off your internet connection and open it again** to be sure
everything you need is there.

## Commands

You do not need these: everything common is in the browser. The terminal
commands still work.

| Command | What it does |
|---|---|
| `readyshelf` | Open ReadyShelf in your browser |
| `readyshelf setup` | Choose languages, maps and resources in the terminal |
| `readyshelf password` | Allow managing from other devices (`password off` to stop) |
| `readyshelf languages` | List Wikipedia languages with sizes |
| `readyshelf search water` | Search everything Kiwix offers |
| `readyshelf install fr maps_en_canada` | Download by language code or name |
| `readyshelf check` | Show available updates |
| `readyshelf update` | Install available updates |
| `readyshelf remove NAME` | Delete an item |
| `readyshelf verify` | Check files for damage and offer to repair them |
| `readyshelf plan` | Save a blank household plan to print |
| `readyshelf checklist` | Show the before, during and after summary |
| `readyshelf checklist --save` | Keep the official checklist PDF offline |

Run `readyshelf help` for all options.

## Space

Approximate sizes in December 2026:

| Item | Size |
|---|---|
| English Wikipedia with images | 130 GB |
| English Wikipedia without images | 53 GB |
| French Wikipedia without images | 13 GB |
| Map of the whole world | 78 GB |
| Map of Canada | 11 GB |

- An update downloads the whole new file. The old one is deleted only after the
  new one is verified. If there is not room for both, ReadyShelf warns you and
  asks before deleting the old one first.
- Drives formatted as FAT32 cannot hold files over 4 GB. Use exFAT, NTFS or ext4.

## Raspberry Pi

Use a 64-bit system and an external drive. To build for a Pi on another
computer: `GOOS=linux GOARCH=arm64 go build` (32-bit: `GOARCH=arm`).

    ./readyshelf --dir /mnt/library setup
    ./readyshelf --dir /mnt/library --lan

`--lan` lets phones and computers on your network read the library, at the
address it prints. Other devices can only read. To add or remove items from a
phone, set a password on the Pi first:

    ./readyshelf --dir /mnt/library password

The connection on your home network is not encrypted, so use `--lan`, and sign
in, only on a network you trust.

ReadyShelf uses two ports: 8090 for its own pages and 8091 for the downloaded
content. Keeping them apart stops anything inside a download from changing your
library. Open both if your Pi has a firewall.

To start it with the Pi, see [packaging/readyshelf.service](packaging/readyshelf.service).
It never updates by itself. Updates are offered on the home page, or run
`readyshelf --dir /mnt/library update`.

## Good to know

- Medical content is reference material, not a substitute for professional care.
- Some resources are written for the US or UK. Local rules and emergency numbers
  differ.
- Each download keeps its own licence and attribution.
- ReadyShelf is an independent project. It is not affiliated with or endorsed by
  Kiwix, the Wikimedia Foundation or the Government of Canada.

## Contributing

The plan and current phase are in [DESIGN.md](DESIGN.md).

Run `go vet ./... && go test ./...` before sending a change. Suggested resources
are listed in [resources.go](resources.go); additions from official or widely
reviewed sources are welcome, especially Canadian and French-language ones.

## License

[MIT](LICENSE), for ReadyShelf's own code.
