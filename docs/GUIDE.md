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
   - **For an emergency:** first aid, water and food, homesteading, repairs,
     radio, planning, general skills, printable PDF guides, videos and home
     networks. Check the date and country of each. Some are unofficial
     collections.
   - **Offline maps:** the whole world is very large. One country or region is
     often enough.
   - **Checklist and household plan.**
4. Press **Review**, check the size against your free space, then **Start
   downloading**. To save somewhere else, such as an external drive, choose it
   under **Save to** first.

Large downloads can take hours. You may close the browser page, but leave
ReadyShelf running. If something stops it, open it again and press **Continue**.

## Saving to an external drive
Downloads can be saved in any folder. ReadyShelf remembers where each one is, so
they can even be on different drives.

1. Connect the drive to the computer that runs ReadyShelf.
2. Choose what to download and press **Review**.
3. Under **Save to**, pick the drive, or type the whole path of a folder, for
   example `E:\ReadyShelf` (Windows), `/Volumes/NAME/ReadyShelf` (Mac) or
   `/media/you/NAME/ReadyShelf` (Linux).
4. Press **Check this folder** to see its free space, then **Start
   downloading**. A Mac may ask to let ReadyShelf use the drive: allow it.

Good to know:

- **Press Close ReadyShelf before you eject the drive.** While ReadyShelf is
  running it holds the files open.
- Items on a drive that is unplugged show **Not connected**. The rest still
  work. Connect the drive and reload the page. It is usually found even if it
  now has a different letter or name.
- If you moved the folder yourself, press **Find it** and type where it is now.
- Updates go to the same folder, so connect the drive first.
- If you remove an item while its drive is unplugged, the file is deleted the
  next time you connect it.
- Folders can only be chosen on the computer that runs ReadyShelf, not from a
  phone.
- To move a drive between Windows and Mac, format it as exFAT. Formatting erases
  it, so do this before you download.
- The checklist and household plan stay on the computer.

**Using the drive on another computer:** install ReadyShelf there (keep a copy
of the installer on the drive), connect the drive, open ReadyShelf and press
**Add a folder of downloads**. This needs no internet and copies nothing.

## Test it
Turn off Wi-Fi and mobile data. Close ReadyShelf, open it again, and read an
article and a map. If it works now, it will work when you need it.

## Print what you should not depend on a computer for
On **Prepare**, print the household plan, the checklist and the radio guide, and
fill in the plan by hand. Power can fail too.

## Radio
**Radio guide** on the home page covers what you can still listen to, radios you
can use without a certificate, amateur radio and how to build a simple receiver.
It is built in, so there is nothing to download. For more, choose **Radio and
communication** when you add.

## Food from the land
The homesteading collections help with gardening, animals, fishing, hunting and
wild food, but they are not a local field guide. Never eat a wild plant or
mushroom unless someone who knows local species has confirmed it. Get the
hunting and fishing rules for your area, and a printed field guide, while you
can.

## Reading and searching
Choose an item on the home page. To search, type a word, pick where to look,
and press **Search**. Maps have their own search box.

## Keeping it up to date
ReadyShelf checks for newer versions when it starts, and only offers them:
**Update**, **Not now**, or **Skip this version**. An update downloads the whole
item again. The old copy stays until the new one is verified.

It also asks GitHub whether there is a newer ReadyShelf, and links to the
download if there is. It does not install it: see
[Upgrading](INSTALL.md#upgrading).

**Settings** lets you:

- **Check for updates automatically** (on to begin with). Turn it off to stop
  ReadyShelf contacting GitHub and Kiwix when it opens. **Check now** still
  works, and **Add** still needs Kiwix's list of downloads.
- **Tell me about pre-release versions** (off to begin with). These are early
  test versions that may have bugs; leave it off on a computer you rely on.
  Until ReadyShelf has its first full release, you are told about pre-releases
  either way.
- **Show skipped updates again**, if you chose **Skip this version**.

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
| A drive will not eject | Press **Close ReadyShelf**, then eject it. |
| "Not connected" | Connect the drive and reload the page. If you moved the folder, press **Find it**. |
| Forgot the password | Run `readyshelf password` again on that computer. |

## What ReadyShelf is not
Medical and safety material is reference only, not professional care. Some of
it is written for the US or UK: rules and emergency numbers differ. In an
emergency, follow official Canadian instructions.
