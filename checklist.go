package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	checklistFile = "digital-disruption-checklist.pdf"
	checklistPDF  = "https://www.cyber.gc.ca/sites/default/files/digital-disruption-checklist.pdf"
	checklistPage = "https://www.cyber.gc.ca/en/guidance/digital-disruption-checklist"
	kitPage       = "https://www.canada.ca/en/services/policing/emergencies/preparedness/get-prepared/emergency-kits/get-kit.html"
)

// checklistSummary is our own short summary, not the official text.
const checklistSummary = `Preparing for a digital disruption

A short summary of the Digital disruption checklist from the Canadian Centre
for Cyber Security (dated 2026-12-15). ReadyShelf is not affiliated with or
endorsed by the Government of Canada. Read the original:
` + checklistPage + `

ReadyShelf can help with
  [ ] Offline maps: download them, then test them
  [ ] Checking that your devices work with Wi-Fi and mobile data turned off
      (open ReadyShelf with the internet disconnected)
  [ ] Reference information you may need while websites are down

Only you can do these
  Technology
  [ ] Strong, unique passphrases, a password manager and multi-factor login
  [ ] Automatic updates turned on
  [ ] Backups that you have tested, with an encrypted copy kept offline
  Money
  [ ] More than one way to pay, plus some cash in small bills
  [ ] Printed bank, credit card and insurance details, stored securely
  [ ] If a payment seems to fail, check its status before trying again
  Household plan
  [ ] A contact outside your area, meeting places and check-in times
  [ ] Phone numbers on paper
  [ ] A backup plan for anyone relying on medical devices, refrigerated
      medication, accessibility technology or home care
  Paper records
  [ ] Emergency contacts, medical, insurance and utility details, local maps
  Scams and false information
  [ ] A list of official sources, and a family "safe word" for urgent requests
  [ ] Never give passwords, bank details or login codes to unexpected callers
  Supplies and testing
  [ ] An emergency kit and supplies for at least 72 hours, including four litres
      of water per person per day. Official kit list:
      ` + kitPage + `
  [ ] Backup power, other ways to communicate, manual control of smart devices
  [ ] A plan shared with family and neighbours, reviewed regularly
  Afterwards
  [ ] Check accounts for several weeks, change exposed passwords, report fraud
`

// saveChecklist stores the official PDF in the library. It comes from its
// publisher rather than shipping with ReadyShelf, so the text is current.
// Canada.ca refuses automated downloads of the kit list, so that one is a link.
func (a *App) saveChecklist(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	resp, err := a.get(ctx, a.checklistURL)
	if err != nil {
		return fmt.Errorf("could not download the official checklist: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(data), "%PDF-") {
		return errors.New("the official address did not return a PDF; see " + checklistPage)
	}
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(a.path(checklistFile), data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Saved %s. Print a copy too.\nPrint the official emergency kit list from your browser:\n  %s\n", a.path(checklistFile), kitPage)
	return nil
}
