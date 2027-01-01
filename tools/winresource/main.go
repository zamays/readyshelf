// Command winresource writes resource_windows_amd64.syso, which go build puts
// into readyshelf.exe by itself: the icon, and packaging/readyshelf.manifest.
//
//	go run ./tools/winresource
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
)

const (
	iconFile     = "packaging/readyshelf.ico"
	manifestFile = "packaging/readyshelf.manifest"
	outputFile   = "resource_windows_amd64.syso"
)

// Windows's numbers for the kinds of resource.
const (
	typeIcon      = 3
	typeIconGroup = 14
	typeManifest  = 24
	english       = 0x409
)

type resource struct {
	kind, id uint32
	data     []byte
}

func main() {
	if err := write(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func write() error {
	icon, err := os.ReadFile(iconFile)
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(manifestFile)
	if err != nil {
		return err
	}
	out, err := build(icon, manifest)
	if err != nil {
		return err
	}
	return os.WriteFile(outputFile, out, 0o644)
}

// build makes an object file with one section, .rsrc.
func build(icon, manifest []byte) ([]byte, error) {
	list, err := icons(icon)
	if err != nil {
		return nil, err
	}
	section, addresses := tree(append(list, resource{typeManifest, 1, manifest}))

	const header, sectionHeader, relocation = 20, 40, 10
	var out bytes.Buffer
	put := func(v ...any) {
		for _, x := range v {
			binary.Write(&out, binary.LittleEndian, x)
		}
	}
	start := uint32(header + sectionHeader)
	relocations := start + uint32(len(section))
	symbols := relocations + uint32(relocation*len(addresses))
	// File header: x64, 1 section, no date, 1 symbol.
	put(uint16(0x8664), uint16(1), uint32(0), symbols, uint32(1), uint16(0), uint16(0))
	// Section header: data that can be read.
	put([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint32(0), uint32(len(section)), start,
		relocations, uint32(0), uint16(len(addresses)), uint16(0), uint32(0x40000040))
	out.Write(section)
	for _, at := range addresses {
		const relativeAddress = 3
		put(at, uint32(0), uint16(relativeAddress))
	}
	// The one symbol, for the section, and an empty table of long names.
	put([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), int16(1), uint16(0), uint8(3), uint8(0), uint32(4))
	return out.Bytes(), nil
}

// icons takes an .ico file apart: Windows keeps each size as its own resource,
// and a list of them.
func icons(ico []byte) ([]resource, error) {
	const header, entry = 6, 16
	bad := errors.New("the icon file is damaged")
	if len(ico) < header {
		return nil, bad
	}
	n := int(binary.LittleEndian.Uint16(ico[4:]))
	if len(ico) < header+n*entry {
		return nil, bad
	}
	var out []resource
	group := bytes.Clone(ico[:header])
	for i := range n {
		e := ico[header+i*entry:][:entry]
		size, at := uint64(binary.LittleEndian.Uint32(e[8:])), uint64(binary.LittleEndian.Uint32(e[12:]))
		if at+size > uint64(len(ico)) {
			return nil, bad
		}
		id := uint32(i + 1)
		out = append(out, resource{typeIcon, id, ico[at : at+size]})
		// The same entry, with the resource's number for the place in the file.
		group = binary.LittleEndian.AppendUint16(append(group, e[:12]...), uint16(id))
	}
	return append(out, resource{typeIconGroup, 1, group}), nil
}

// tree lays the resources out as Windows wants them: folders by kind, then by
// number, then by language. The list must be in that order. addresses are
// where the linker has to fill in where the data ends up.
func tree(list []resource) (section []byte, addresses []uint32) {
	const folder, entry, leaf, subfolder = 16, 8, 16, 0x80000000
	var kinds [][]resource
	for i, r := range list {
		if i == 0 || r.kind != list[i-1].kind {
			kinds = append(kinds, nil)
		}
		kinds[len(kinds)-1] = append(kinds[len(kinds)-1], r)
	}
	var out bytes.Buffer
	put := func(v ...uint32) { binary.Write(&out, binary.LittleEndian, v) }
	open := func(entries int) { put(0, 0, 0, uint32(entries)<<16) }

	byNumber := uint32(folder + entry*len(kinds))
	byLanguage := byNumber + uint32(folder*len(kinds)+entry*len(list))
	leaves := byLanguage + uint32((folder+entry)*len(list))
	data := leaves + uint32(leaf*len(list))

	open(len(kinds))
	at := byNumber
	for _, k := range kinds {
		put(k[0].kind, subfolder|at)
		at += uint32(folder + entry*len(k))
	}
	at = byLanguage
	for _, k := range kinds {
		open(len(k))
		for _, r := range k {
			put(r.id, subfolder|at)
			at += folder + entry
		}
	}
	for i := range list {
		open(1)
		put(english, leaves+uint32(leaf*i))
	}
	at = data
	for _, r := range list {
		addresses = append(addresses, uint32(out.Len()))
		put(at, uint32(len(r.data)), 0, 0)
		at += uint32(len(r.data)+7) &^ 7
	}
	for _, r := range list {
		out.Write(r.data)
		out.Write(make([]byte, -len(r.data)&7))
	}
	return out.Bytes(), addresses
}
