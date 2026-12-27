# Installing ReadyShelf

The reader is included: there is nothing else to install. You need the internet
once, to download your library.

The installers are **not signed** yet, so Windows and macOS warn you about them.
Check you got the file from https://github.com/zamays/readyshelf.

## Windows
1. Run `readyshelf-…-windows-setup.exe`. If Windows says it protected your PC,
   choose **More info**, then **Run anyway**.
2. Open **ReadyShelf** from the desktop or Start menu. It opens in your web
   browser; a black window stays open while it runs.

## Mac
1. Open the `.dmg` for your chip (**apple** for M1 or newer, otherwise
   **intel**) and drag ReadyShelf onto Applications.
2. Open it. macOS will refuse the first time: go to **System Settings →
   Privacy & Security** and choose **Open Anyway**.

## Linux and Raspberry Pi
Download the `.deb` for your computer (`amd64` for a PC, `arm64` for a 64-bit
Pi, `armhf` for a 32-bit Pi), then:

    sudo apt install ./readyshelf_…_arm64.deb

Open **ReadyShelf** from the menu, or type `readyshelf`. Other systems can
unpack the `.tar.gz` and run `./readyshelf`.

To start it with the Pi and share the library on your home network:

    sudo systemctl enable --now readyshelf@$USER

See [readyshelf.service](../packaging/readyshelf.service) for using an external
drive, and the [README](../README.md#raspberry-pi) for managing it from a phone.

## Closing and removing
Press **Close ReadyShelf** at the bottom of its home page. Removing the program
does not remove your downloads; delete the `ReadyShelf` folder in your home
folder for that.

## First test
Add a small item (Wikipedia `cr`, without images). Turn Wi-Fi off, close
ReadyShelf, open it again and check you can still read it.
