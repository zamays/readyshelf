package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

//go:embed web/print/plan.html
var planForm []byte

//go:embed web/print/radio.html
var radioGuide []byte

const (
	planFile      = "household-plan.html"
	radioFile     = "radio-guide.html"
	guidePage     = "https://www.cyber.gc.ca/en/guidance/preparing-digital-disruption-itsap10009"
	checklistFile = "digital-disruption-checklist.pdf"
	checklistPDF  = "https://www.cyber.gc.ca/sites/default/files/digital-disruption-checklist.pdf"
	checklistPage = "https://www.cyber.gc.ca/en/guidance/digital-disruption-checklist"
	kitPage       = "https://www.canada.ca/en/services/policing/emergencies/preparedness/get-prepared/emergency-kits/get-kit.html"
)

// checklistSummary is our own short summary, not the official text.
const checklistSummary = `Preparing for a digital disruption

A short summary of two publications from the Canadian Centre for Cyber
Security. ReadyShelf is not affiliated with or endorsed by the Government of
Canada. Read the originals:
  Checklist: ` + checklistPage + `
  Guide:     ` + guidePage + `

Official Canadian sources (open and print them while you are online)
  Emergency preparedness guide:
  https://www.getprepared.gc.ca/cnt/rsrcs/pblctns/yprprdnssgd/

ReadyShelf can help with
  [ ] Offline maps: download them, then test them
  [ ] Checking that your devices work with Wi-Fi and mobile data turned off
      (open ReadyShelf with the internet disconnected)
  [ ] Reference information you may need while websites are down
  [ ] A household plan to print and fill in: run "readyshelf plan"

BEFORE: only you can do these
  Services
  [ ] List the services and devices you depend on, and a backup for each
  Technology
  [ ] Strong, unique passphrases, a password manager and multi-factor login
  [ ] Automatic updates turned on
  [ ] Backups that you have tested, with an encrypted copy kept offline
  [ ] Default passwords changed on smart devices, and internet access turned off
      for those that do not need it
  Money
  [ ] More than one way to pay, plus some cash in small bills
  [ ] Printed bank, credit card and insurance details, stored securely
  Household plan
  [ ] A contact outside your area, meeting places and check-in times
  [ ] Phone numbers on paper
  [ ] A backup plan for anyone relying on medical devices, refrigerated
      medication, accessibility technology or home care
  Paper records
  [ ] Emergency contacts, medical, insurance and utility details, local maps
  [ ] Locations of nearby hospitals, police stations and shelters
  Scams and false information
  [ ] A list of official sources, and a family "safe word" for urgent requests
  [ ] Never give passwords, bank details or login codes to unexpected callers
  Supplies and testing
  [ ] An emergency kit and supplies for at least 72 hours, including four litres
      of water per person per day. Official kit list:
      ` + kitPage + `
  [ ] Backup power, a crank or battery radio, other ways to communicate
  [ ] Physical keys, and instructions for running devices by hand
  [ ] A plan shared with family and neighbours, reviewed regularly

DURING
  [ ] Follow official updates, by radio if needed, and save power and supplies
  [ ] Check information against a second trusted source; audio and video can
      be faked
  [ ] If a payment seems to fail, note the details and check with the bank
      before trying again
  [ ] Keep security settings on, and do not plug in unknown USB drives or
      install software you cannot verify
  [ ] Write down payments, messages and document changes as you make them

AFTER, once your provider confirms service is safely restored
  [ ] Change passwords for email, banking and government accounts
  [ ] Update your devices from official sources
  [ ] Watch accounts and transactions for several weeks
  [ ] Report fraud to police, your bank and the Canadian Anti-Fraud Centre
      (1-888-495-8501), and cyber incidents to the Cyber Centre
      (1-833-CYBER-88)
  [ ] Update your plan with what you learned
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
	if err := writeSynced(a.path(checklistFile), data); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Saved %s. Print a copy too.\nPrint the official emergency kit list from your browser:\n  %s\n", a.path(checklistFile), kitPage)
	return nil
}

// saveRadioGuide writes a copy of the built-in radio guide to print. Unlike the
// plan there is nothing to fill in, so an older copy is replaced.
func (a *App) saveRadioGuide() error {
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	if err := writeSynced(a.path(radioFile), radioGuide); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Saved the radio guide: %s\nOpen it in a browser and print it.\n", a.path(radioFile))
	return nil
}

// savePlan writes a blank household plan. It never overwrites one that is
// already there, because someone may have filled it in on the computer.
func (a *App) savePlan() error {
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(a.path(planFile), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, os.ErrExist) {
		fmt.Fprintf(a.out, "You already have a household plan: %s\n", a.path(planFile))
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(planForm); err != nil {
		f.Close()
		return err
	}
	fmt.Fprintf(a.out, "Saved a blank household plan: %s\nOpen it in a browser, print it and fill it in by hand.\n", a.path(planFile))
	return f.Close()
}
