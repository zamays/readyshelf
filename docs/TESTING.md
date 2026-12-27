# Manual tests

Automated tests cover the logic on Linux, Windows and macOS, and the live test
(`scripts/smoke.sh`) runs the real reader on those systems. These need a person.

## Any computer
Follow [TRY-ME.txt](../packaging/TRY-ME.txt).

## Raspberry Pi
Use a 64-bit system (Raspberry Pi OS Bookworm or newer) and an external drive
formatted as ext4 or exFAT.

1. Install the reader: `sudo apt install kiwix-tools`, then
   `kiwix-serve --version`. It must be 3.4.0 or newer for maps.
2. Copy `readyshelf` to `/usr/local/bin` and run
   `readyshelf --dir /mnt/library setup` (include a small map), then
   `readyshelf --dir /mnt/library password`.
3. Install [the service](../packaging/readyshelf.service), setting your user
   name and drive folder. Reboot. `systemctl status readyshelf` shows running.
4. On a phone on the same network, open `http://<pi-address>:8090/`. Open an
   article and move around the map. Sign in, add a small item, then remove it.
5. From the phone, add iFixit, then unplug the Pi. After restarting, sign in
   again and press Continue. When done, press "Check files for damage".
6. Disconnect the router from the internet and repeat step 4.

Report: Pi model, system version, drive type, the step and the exact message.
