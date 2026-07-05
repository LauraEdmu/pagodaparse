package main

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"text/tabwriter"
)

const defaultSaveFileName = "PagodaGP_Main.sav"

type FoundValue struct {
	Variable    string
	Value       int64
	ValueOffset int
	StateOffset int
}

func main() {
	var (
		saveFile  string
		prefix    = flag.String("prefix", "Progression.", "variable name prefix to search backwards for")
		window    = flag.Int("window", 4096, "how many bytes to search backwards for the variable name")
		maxGap    = flag.Int("max-gap", 64, "max bytes between CurrentState and Int64Property")
		valueSkip = flag.Int("value-skip", 9, "bytes to skip after Int64Property\\0 before reading int64")
		asCSV     = flag.Bool("csv", false, "output as CSV")
	)

	flag.StringVar(&saveFile, "savefile", "", "path to the .sav file")
	flag.StringVar(&saveFile, "s", "", "path to the .sav file")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [options] [file.sav]\n\n", os.Args[0])
		fmt.Fprintln(os.Stderr, "If no save file is given, the program tries to find PagodaGP_Main.sav automatically.")
		fmt.Fprintln(os.Stderr)
		flag.PrintDefaults()
	}

	flag.Parse()

	path, err := chooseSaveFile(saveFile, flag.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n\n", err)
		flag.Usage()
		os.Exit(2)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to read save file %q: %v\n", path, err)
		os.Exit(1)
	}

	found := scanSave(data, *prefix, *window, *maxGap, *valueSkip)

	if *asCSV {
		writeCSV(found)
		return
	}

	fmt.Printf("Save file: %s\n\n", path)
	writeTable(found)
}

func chooseSaveFile(flagPath string, positionalArgs []string) (string, error) {
	if flagPath != "" {
		return flagPath, nil
	}

	if len(positionalArgs) > 1 {
		return "", fmt.Errorf("too many positional arguments")
	}

	if len(positionalArgs) == 1 {
		return positionalArgs[0], nil
	}

	path, tried := autoDetectSaveFile()
	if path != "" {
		return path, nil
	}

	return "", fmt.Errorf(
		"could not automatically find %s\ntried:\n%s\n\nUse --savefile or -s to provide the path manually",
		defaultSaveFileName,
		formatTriedPaths(tried),
	)
}

func autoDetectSaveFile() (string, []string) {
	var tried []string

	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		path := filepath.Join(localAppData, "Pagoda", "Saved", "SaveGames", defaultSaveFileName)
		tried = append(tried, path)

		if fileExists(path) {
			return path, tried
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		path := filepath.Join(home, "AppData", "Local", "Pagoda", "Saved", "SaveGames", defaultSaveFileName)
		tried = append(tried, path)

		if fileExists(path) {
			return path, tried
		}
	}

	return "", tried
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}

	return !info.IsDir()
}

func formatTriedPaths(paths []string) string {
	if len(paths) == 0 {
		return "  <no default paths available>"
	}

	var out string
	for _, path := range paths {
		out += "  " + path + "\n"
	}

	return out
}

func scanSave(data []byte, prefix string, window int, maxGap int, valueSkip int) []FoundValue {
	currentState := []byte("CurrentState\x00")
	int64Property := []byte("Int64Property\x00")

	var results []FoundValue

	searchFrom := 0

	for {
		rel := bytes.Index(data[searchFrom:], currentState)
		if rel == -1 {
			break
		}

		stateOffset := searchFrom + rel
		afterState := stateOffset + len(currentState)

		searchEnd := min(afterState+maxGap, len(data))
		typeRel := bytes.Index(data[afterState:searchEnd], int64Property)
		if typeRel == -1 {
			searchFrom = afterState
			continue
		}

		typeOffset := afterState + typeRel
		typeEnd := typeOffset + len(int64Property)

		valueOffset := typeEnd + valueSkip
		if valueOffset+8 > len(data) {
			searchFrom = afterState
			continue
		}

		value := int64(binary.LittleEndian.Uint64(data[valueOffset : valueOffset+8]))

		variable := findVariableName(data, stateOffset, prefix, window)
		if variable == "" {
			variable = "<unknown>"
		}

		results = append(results, FoundValue{
			Variable:    variable,
			Value:       value,
			ValueOffset: valueOffset,
			StateOffset: stateOffset,
		})

		searchFrom = afterState
	}

	return results
}

func findVariableName(data []byte, before int, prefix string, window int) string {
	start := max(0, before-window)
	area := data[start:before]

	prefixBytes := []byte(prefix)

	pos := bytes.LastIndex(area, prefixBytes)
	if pos == -1 {
		return ""
	}

	absoluteStart := start + pos

	end := absoluteStart
	for end < len(data) && data[end] != 0 {
		end++
	}

	if end <= absoluteStart {
		return ""
	}

	nameBytes := data[absoluteStart:end]
	if !isPrintableASCII(nameBytes) {
		return ""
	}

	return string(nameBytes)
}

func isPrintableASCII(b []byte) bool {
	if len(b) == 0 {
		return false
	}

	for _, c := range b {
		if c < 0x20 || c > 0x7E {
			return false
		}
	}

	return true
}

func writeTable(values []FoundValue) {
	fmt.Printf("Found %d values\n\n", len(values))

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)

	fmt.Fprintln(w, "VALUE_OFFSET\tVALUE\tVARIABLE")
	for _, v := range values {
		fmt.Fprintf(w, "0x%08X\t%d\t%s\n", v.ValueOffset, v.Value, v.Variable)
	}

	w.Flush()
}

func writeCSV(values []FoundValue) {
	w := csv.NewWriter(os.Stdout)

	_ = w.Write([]string{"value_offset_hex", "value_offset_dec", "value", "variable"})

	for _, v := range values {
		_ = w.Write([]string{
			fmt.Sprintf("0x%08X", v.ValueOffset),
			strconv.Itoa(v.ValueOffset),
			strconv.FormatInt(v.Value, 10),
			v.Variable,
		})
	}

	w.Flush()
}
