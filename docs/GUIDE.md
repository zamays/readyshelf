# Using ReadyShelf

ReadyShelf keeps Wikipedia, maps and emergency references on your computer, so
you can read them when the internet is down. **Set it up while the internet
works.**

Install it first: [INSTALL.md](INSTALL.md).

## Choose what to keep
1. Open ReadyShelf. It appears in your web browser.
2. Press **Choose what to download** (later: **Add**).
3. Tick what you want:
   - **Wikipedia** in your language. "Without images" is much smaller.
     "Introductions only" is smallest.
   - **For an emergency:** first aid, water, food, repairs and planning. Check
     the date and country of each. Some are unofficial collections.
   - **Offline maps:** the whole world is very large. One country or region is
     often enough.
   - **Checklist and household plan.**
4. Press **Review**, check the size against your free space, then **Start
   downloading**.

Large downloads can take hours. You may close the browser page, but leave
ReadyShelf running. If something stops it, open it again and press **Continue**.

## Test it
Turn off Wi-Fi and mobile data. Close ReadyShelf, open it again, and read an
article and a map. If it works now, it will work when you need it.

## Print what you should not depend on a computer for
On **Prepare**, print the household plan and the checklist, and fill in the
plan by hand. Power can fail too.

## Reading and searching
Choose an item on the home page. To search, type a word, pick where to look,
and press **Search**. Maps have their own search box.

## Keeping it up to date
ReadyShelf checks for newer versions when it starts, and only offers them:
**Update**, **Not now**, or **Skip this version**. An update downloads the whole
item again. The old copy stays until the new one is verified.

Check about twice a year, and print a new plan when your details change.

## Removing and repairing
**Remove** deletes an item. **Check files for damage** finds broken files and
offers to download them again.

## Phones and other computers
Run ReadyShelf with `--lan` (on a Raspberry Pi service, this is already on) and
open the address it shows. Other devices can read only, unless you set a
password with `readyshelf password`. The connection is not encrypted, so use it
only on a network you trust.

## If something goes wrong
| Problem | What to do |
|---|---|
| "Adding needs the internet" | Connect, then press **Try again**. Reading still works. |
| "Not enough free space" | Choose a smaller edition, or use a bigger drive. |
| "Port … is already in use" | Another program uses it. Start with `--port 8100`. |
| A drive refuses large files | It is formatted as FAT32. Use exFAT, NTFS or ext4. Reformatting erases it. |
| Forgot the password | Run `readyshelf password` again on that computer. |

## What ReadyShelf is not
Medical and safety material is reference only, not professional care. Some of
it is written for the US or UK: rules and emergency numbers differ. In an
emergency, follow official Canadian instructions.
