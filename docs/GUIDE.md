# Using ReadyShelf

ReadyShelf keeps Wikipedia, maps and emergency references on your computer, so
you can read them when the internet is down. **Set it up while the internet
works.**

Install it first: [INSTALL.md](INSTALL.md).

## Choose what to keep
1. Open ReadyShelf. It appears in your web browser.
2. Press **Choose what to download** (later: **Add**).
3. Tick what you want. The links at the top lead to each part of the page.
   Press a topic to open it. The number and total size of what you have chosen
   stay at the bottom, beside **Review**.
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
   downloading**. Read any warning there: one edition of Wikipedia per language
   is enough, and the whole-world map already includes each country. To save
   somewhere else, such as an external drive, choose it under **Save to**
   first.

Large downloads can take hours. You may close the browser page, but leave
ReadyShelf running. If something stops it, open it again and press **Continue**.

## The ReadyShelf icon
On Windows and Mac, an icon shows that ReadyShelf is running, even when none of
its pages is open. It is in the menu bar at the top of the screen on a Mac, and
beside the clock on Windows, perhaps behind the **^** arrow. Click it to:

- **Open library**, which brings the pages back.
- See what ReadyShelf is doing, such as a download or reading your manuals.
- Open an update, when there is one.
- **Quit ReadyShelf**. It asks first if a download, a file check or adding
  manuals would be cut off.

There is no icon on Linux, or when ReadyShelf was started with `--no-browser`.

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

## My manuals
Keep the manuals for your own things, such as a furnace, generator, well pump,
radio or car, next to the rest of your library.

Open **My manuals** on the home page. Save each PDF with your web browser
while the internet works, then add it:

- **Drag and drop** your PDFs onto the page and press **Add**. You can drop
  several at once. This is the easiest way on a computer.
- **Choose files** with the same box, on a phone or tablet. From another device,
  this needs `--lan` and a password
  (see [Phones and other computers](#phones-and-other-computers)).
- **Copy into the folder:** the page shows it, on the computer that runs
  ReadyShelf.

Adding a file through the page copies it: your original stays where it is, and
deleting the manual in ReadyShelf does not touch it. Each file can be up to
512 MB.

To remove one, press **Delete** beside it and confirm. The file is erased, and
ReadyShelf keeps no copy. Adding a manual never replaces one you have. Anyone
who can open ReadyShelf can read them.

The search looks inside your manuals, in English only: see
[Manuals and PDFs](#manuals-and-pdfs).

## Keep everything in one place
- **List what you own:** furnace, water heater, sump and well pumps, generator,
  stove, fridge, router, radios, car, power tools. Add a manual for each.
- **Name by item first**, so the list groups itself: `Furnace - Brand Model -
  owner's manual`. Add `- wiring` or `- parts` for extra documents.
- **Add your own notes as PDFs:** where the water and gas shut-offs are, filter
  sizes, fuse ratings, photos of model labels. Leave out passwords, account
  numbers and ID documents.
- **Print the few you need in a power cut**, such as the generator's.
- **One drive for everything:** downloads can go to an external drive, but
  manuals, the household plan and the checklist stay in the library folder. To
  keep those on the drive too, run `readyshelf --dir /path/to/folder`, and use
  the same `--dir` every time.
- **Keep a second copy** of the `manuals` folder, for example on a USB stick.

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
Choose an item on the home page, or type one or more words under **Search
everything** and press **Search**. This works without the internet, on any
device that can open ReadyShelf.

- Results are grouped by download, with a few from each. Press **More from this
  download** for the rest, or narrow the search by topic, download or language.
- A page must have every word you type. If nothing is found, try fewer words.
- The search looks inside most downloads, PDF guides and your own manuals. For
  some downloads it can check only page titles. **What was searched** at the end
  of the results says which.
- If a large download answers too slowly, the other results are still shown,
  with a link to search that one by itself.
- Maps have their own search box: open the map to find a place.

### Manuals and PDFs
Kiwix prepares most downloads for searching. For your manuals, PDF guides, PDF
collections and a few other downloads, ReadyShelf reads the text itself. It does
this in the background, on your computer, starting shortly after you add
something. A manual takes seconds. A large download can take from minutes to
some hours, longest on a Raspberry Pi. You can keep reading and searching, or
close ReadyShelf: it carries on next time.

It reads them only so that the search can find words inside them. The text is
saved in your library folder, and nothing from your files is sent over the
internet. Anyone who can open your ReadyShelf, including other devices if you
share it on your network, can search and open your manuals. If you delete a
manual in ReadyShelf, the text saved from it is deleted too.

**Only English is supported.** Manuals in other languages can still be opened and
found by name, but searching inside them may miss words. Some, such as
Japanese or Arabic, cannot be read at all.

In these manuals and PDFs:

- A result opens the PDF at the page, in most web browsers. Some, mainly on
  phones, open it at the start: the result says which page to go to.
- Other endings are found too: *filter* also finds *filters*.
- For an exact phrase, put it in quotation marks: `"shut off valve"`.
- If hardly anything is found, ReadyShelf looks for a word spelled almost the
  same, and tells you what it searched for instead.
- A scan is a picture of each page, with no text to search. ReadyShelf lists the
  PDFs it could not read. You can still open them.
- For collections of videos, only the titles are searched.

**Settings**, under **Search inside manuals and PDFs**, shows what is being read and
how much space it uses. There you can stop it, start it again, or read
everything again if results are wrong. The text is kept in the `search-index`
folder in your library folder. It is safe to delete: ReadyShelf makes it again.

## Making it easier to read
Open **Settings**. Under **Display** you can choose:

- **Colors:** match my device, light, dark, or high contrast (light or dark).
- **Text size:** normal, large or extra large.
- **Text spacing:** normal or wider.
- **Font:** standard, or a more readable one that your device already has.

Press **Save display**. Each phone or computer keeps its own choices, and no
password is needed. They change ReadyShelf's own pages, not the articles, maps
and pages to print. To make those larger, use your browser's zoom.

## Keeping it up to date
ReadyShelf checks for newer versions when it starts and about once a day while
it runs, and lists them under **Updates and unfinished downloads** on the home
page. You choose:
**Update**, **Not now**, or **Skip this version**. An update downloads the whole
item again. The old copy stays until the new one is verified.

It also asks GitHub whether there is a newer ReadyShelf, and links to the
download if there is. It installs it only if you turn on **Update now** and
press it: see below.

Under **Updates**, **Settings** lets you:

- **Check for updates automatically** (on to begin with). Turn it off to stop
  ReadyShelf contacting GitHub and Kiwix by itself. **Check now** still
  works, and **Add** still needs Kiwix's list of downloads.
- **Tell me about pre-release versions** (off to begin with). These are early
  test versions that may have bugs; leave it off on a computer you rely on.
  Until ReadyShelf has its first full release, you are told about pre-releases
  either way.
- **Show an "Update now" button** (off to begin with). Only the computer
  running ReadyShelf sees this.
- **Show skipped updates again**, if you chose **Skip this version**.

### Update now
With the button turned on, the computer running ReadyShelf offers **Update
now** beside a newer version. ReadyShelf downloads it, checks that it was
signed by ReadyShelf's maker, then closes and opens again. Other devices cannot
press it.

- It waits until no download, file check or manual upload is running.
- The version you had is kept. If the new one does not start, ReadyShelf goes
  back by itself. Later, **Settings** has **Go back to version …**.
- On Windows and Mac, you should not need to approve the new version by hand.
- **Linux package (`.deb`):** ReadyShelf downloads and checks the file, then
  shows the command that installs it. It never asks for your password.
- **Raspberry Pi with no screen:** over SSH, run `readyshelf self-update`, then
  the commands it shows.
- The button does not appear if ReadyShelf was started as a service or with
  `--no-browser`, if you may not change the program's folder, or on a Mac if
  ReadyShelf was not moved into Applications. Use
  [Upgrading](INSTALL.md#upgrading) then.

Check about twice a year, and print a new plan when your details change.

## Removing and repairing
**Remove** deletes an item. **Check files for damage** finds broken files and
offers to download them again.

## Phones and other computers
Run ReadyShelf with `--lan` (on a Raspberry Pi service, this is already on) and
open the address it shows. Other devices can only read, and choose their own
**Display** settings, unless you set a password with `readyshelf password`. The connection is not encrypted, so use it
only on a network you trust.

## If something goes wrong
| Problem | What to do |
|---|---|
| "Adding needs the internet" | Connect, then press **Try again**. Reading still works. |
| "Not enough free space" | Choose a smaller edition, or use a bigger drive. |
| "Port … is already in use" | Another program uses it. Start with `--port 8100`. |
| A drive refuses large files | It is formatted as FAT32. Use exFAT, NTFS or ext4. Reformatting erases it. |
| A drive will not eject | Press **Close ReadyShelf**, then eject it. |
| Is ReadyShelf still running? | On Windows and Mac, look for [its icon](#the-readyshelf-icon). Opening ReadyShelf again shows its page either way. |
| "Not connected" | Connect the drive and reload the page. If you moved the folder, press **Find it**. |
| "An older copy of ReadyShelf is still running" | Press **Close ReadyShelf** on its home page, then open ReadyShelf again. If it starts with the computer, restart it: `sudo systemctl restart readyshelf@$USER`. |
| Display choices are not kept | Allow cookies for ReadyShelf's address in your browser. Private windows forget them when closed. |
| "Your downloads could not be searched" | The library restarts for a few seconds after something is added or removed. Wait, then search again. |
| A manual is not found by its text | Open **Settings**: it may still be being read, or be a scan without text. |
| Forgot the password | Run `readyshelf password` again on that computer. |

## What ReadyShelf is not
Medical and safety material is reference only, not professional care. Some of
it is written for the US or UK: rules and emergency numbers differ. In an
emergency, follow official Canadian instructions.
