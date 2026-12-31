# ReadyShelf

Keep Wikipedia, maps and emergency references on your own computer, so you can
still read them when the internet is down.

ReadyShelf helps households prepare for a disruption to online services. It
runs on Windows, macOS, Linux and Raspberry Pi. It is free and open source.

## What it does

- Downloads Wikipedia in the languages you choose
- Offers an optional offline map of the world, or of a single country or region
- Offers other resources: first aid, water and food, homesteading (gardening,
  animals, foraging, hunting and fishing), repairs, radio, emergency planning,
  general skills, preparedness videos and home networks
- Offers printable PDF guides from their publishers, such as FEMA's
  *Are You Ready?*
- Includes a short radio guide: listening, talking and building a receiver
- Keeps your own PDF manuals, for your furnace, generator or car: drag and drop
  them in
- Opens in your web browser, without the internet
- Searches everything at once, inside your downloads, PDFs and manuals, and says
  what it could search only by title or name (PDFs and manuals: English only)
- Light, dark and high contrast colors, larger text and wider spacing, chosen on
  each device
- Add, update, check and remove items from the browser, on a computer or a phone
- Saves downloads where you choose, such as an external drive, and remembers
  where they are
- Checks for newer versions of your downloads, and on GitHub for a newer
  ReadyShelf, when it starts, and **never updates without asking** (you can turn
  the checks off in **Settings**)
- Can update itself when you press **Update now** (off until you turn it on),
  from signed releases only, keeping the version before
- Resumes interrupted downloads and verifies every file before using it
- Creates a blank household plan to print and fill in
- Summarises what to do before, during and after a disruption, based on Canada's
  [Digital disruption checklist](https://www.cyber.gc.ca/en/guidance/digital-disruption-checklist)
  and [guide](https://www.cyber.gc.ca/en/guidance/preparing-digital-disruption-itsap10009)

The content and the reader come from the [Kiwix](https://kiwix.org) project.

## Getting started

Download ReadyShelf from the
[Releases page](https://github.com/zamays/readyshelf/releases), install it with
[INSTALL.md](docs/INSTALL.md), then read the [user guide](docs/GUIDE.md).

The installers for Windows, macOS, Linux and Raspberry Pi include everything:
you do not need Go or any other software.

To build from source you need [Go](https://go.dev/dl/) 1.24 or newer (`go
build`) and Kiwix's `kiwix-serve` (3.4.0 or newer for maps) beside the program
or on your PATH. To build the installers, see [build.sh](packaging/build.sh).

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
| `readyshelf install fr --to /mnt/drive/ReadyShelf` | Download into a folder you choose (also works with `setup`) |
| `readyshelf check` | Show available updates |
| `readyshelf update` | Install available updates |
| `readyshelf remove NAME` | Delete an item |
| `readyshelf verify` | Check files for damage and offer to repair them |
| `readyshelf plan` | Save a blank household plan to print |
| `readyshelf radio` | Save the radio guide to print |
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
| Electronics questions and answers | 4.3 GB |
| Project Gutenberg farming books | 3.4 GB |
| Gardening questions and answers | 0.9 GB |

- An update downloads the whole new file. The old one is deleted only after the
  new one is verified. If there is not room for both, ReadyShelf warns you and
  asks before deleting the old one first.
- Drives formatted as FAT32 cannot hold files over 4 GB. Use exFAT, NTFS or ext4.

## Raspberry Pi

Use an external drive, and install the `.deb` as in
[INSTALL.md](docs/INSTALL.md#linux-and-raspberry-pi).

    readyshelf --dir /mnt/library setup
    readyshelf --dir /mnt/library --lan

`--lan` lets phones and computers on your network read the library, at the
address it prints. Other devices can only read. To add or remove items from a
phone, set a password on the Pi first:

    readyshelf --dir /mnt/library password

The connection on your home network is not encrypted, so use `--lan`, and sign
in, only on a network you trust.

`--dir` puts the whole library on the drive. To keep the list of items on the Pi
and only the downloads on a drive, leave out `--dir` and add
`--to /mnt/drive/ReadyShelf` when you run `setup` or `install`. Folders cannot be
chosen from a phone. Stop the service before you unplug a drive.

ReadyShelf uses two ports: 8090 for its own pages and 8091 for the downloaded
content. Keeping them apart stops anything inside a download from changing your
library. Open both if your Pi has a firewall.

To start it with the Pi, see [the service file](packaging/readyshelf.service).
It never updates by itself. Updates are offered on the home page, or run
`readyshelf --dir /mnt/library update`.

## Good to know

- Medical content is reference material, not a substitute for professional care.
- Some resources are written for the US or UK. Local rules and emergency numbers
  differ.
- Never eat a wild plant or mushroom on the strength of a book or website. Check
  hunting, fishing and radio rules where you live.
- Each download keeps its own licence and attribution.
- ReadyShelf is an independent project. It is not affiliated with or endorsed by
  Kiwix, the Wikimedia Foundation or the Government of Canada.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md), and [SECURITY.md](SECURITY.md) to report a
security problem.

## License

[MIT](LICENSE), for ReadyShelf's own code. The installers include Kiwix's
reader, which is GPL; see [the notice](packaging/NOTICE.txt).
