package main

// Linux has no icon: desktops differ too much, and many have no place for one.
const trayPlace = ""

func newTray(func(string)) (trayIcon, error) { return nil, nil }
