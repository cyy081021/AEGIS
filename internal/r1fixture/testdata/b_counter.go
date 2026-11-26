// Authored B fixture. The counter reads bounded stdin; the fixed inspector reads fd 3.
package main

import (
	"bufio"
	"debug/elf"
	"encoding/json"
	"fmt"
	"os"

	"github.com/cyy081021/AEGIS/internal/r1fixture"
)

func main() {
	if r1fixture.HardenSelf() != nil {
		os.Exit(125)
	}
	if len(os.Args) == 2 && os.Args[1] == r1fixture.StructureFlag {
		if err := inspectPinnedELF(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	if len(os.Args) != 1 {
		os.Exit(2)
	}
	counts := map[string]int{}
	s := bufio.NewScanner(os.Stdin)
	s.Buffer(make([]byte, 4096), 1<<20)
	for s.Scan() {
		switch s.Text() {
		case "red", "blue":
			counts[s.Text()]++
		default:
			_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"invalid_record": s.Text()})
			os.Exit(2)
		}
	}
	if s.Err() != nil {
		os.Exit(2)
	}
	_ = json.NewEncoder(os.Stdout).Encode(counts)
}

// The parent passes the verified executable itself as this read-only descriptor.
// No input from the caller selects a path, descriptor or parser option.
func inspectPinnedELF() error {
	pinned := os.NewFile(3, "registered-counter")
	if pinned == nil {
		return fmt.Errorf("fixed program descriptor unavailable")
	}
	defer pinned.Close()
	image, err := elf.NewFile(pinned)
	if err != nil {
		return fmt.Errorf("read fixed ELF: %w", err)
	}
	defer image.Close()
	if image.Class != elf.ELFCLASS64 {
		return fmt.Errorf("unsupported ELF class %s", image.Class)
	}
	report := r1fixture.ELFObservation{
		Class: image.Class.String(), Machine: image.Machine.String(), Entry: image.Entry,
		Sections: []r1fixture.Section{},
	}
	switch image.Data {
	case elf.ELFDATA2LSB:
		report.ByteOrder = "little-endian"
	case elf.ELFDATA2MSB:
		report.ByteOrder = "big-endian"
	default:
		return fmt.Errorf("unsupported ELF byte order %s", image.Data)
	}
	for _, section := range image.Sections {
		if section.Type == elf.SHT_SYMTAB {
			report.HasSymbolTable = true
		}
		if len(report.Sections) < 32 {
			report.Sections = append(report.Sections, r1fixture.Section{
				Name: section.Name, Offset: section.Offset, Size: section.Size,
			})
		}
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
