// aspipe - IP Address to ASN/Country Lookup Tool
//
// Reads IP addresses from stdin and outputs AS number, organization, and country info.
// Uses MMDB databases from https://github.com/iplocate/ip-address-databases
//
// License: CC BY-SA 4.0 for database files
// This code: MIT license

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/oschwald/maxminddb-golang/v2"
	"golang.org/x/term"
)

const (
	userAgent = "ipblocker-ip-lookup/1.0"
)

var (
	countryDBPath = filepath.Join(os.Getenv("HOME"), ".ipblocker", "dbs", "ip-to-country.mmdb")
	asnDBPath     = filepath.Join(os.Getenv("HOME"), ".ipblocker", "dbs", "ip-to-asn.mmdb")
)

// Database URLs
var dbURLs = map[string]string{
	"country": "https://github.com/iplocate/ip-address-databases/raw/refs/heads/main/ip-to-country/ip-to-country.mmdb",
	"asn":     "https://github.com/iplocate/ip-address-databases/raw/refs/heads/main/ip-to-asn/ip-to-asn.mmdb",
}

// Country record structure
type CountryRecord struct {
	ContinentCode string `maxminddb:"continent_code"`
	CountryCode   string `maxminddb:"country_code"`
	CountryName   string `maxminddb:"country_name"`
}

// ASN record structure
type ASNRecord struct {
	ASN    string `maxminddb:"asn"`
	Name   string `maxminddb:"name"`
	Org    string `maxminddb:"org"`
	Domain string `maxminddb:"domain"`
}

// LookupResult holds combined lookup results
type LookupResult struct {
	IP              string `json:"ip"`
	ASN             string `json:"asn"`
	ASName          string `json:"as_name"`
	ASOrg           string `json:"as_org"`
	ASDomain        string `json:"as_domain"`
	CountryCode     string `json:"country_code"`
	CountryName     string `json:"country_name"`
	ContinentCode   string `json:"continent_code"`
}

// ASStats tracks statistics for a single AS
type ASStats struct {
	ASN    string
	Name   string
	Org    string
	Count  int
}

// Global stats tracking
var (
	asStats = make(map[string]*ASStats)
	totalHits int
)

func main() {
	downloadFlag := flag.Bool("download", false, "Download required databases")
	updateFlag := flag.Bool("update", false, "Update/refresh databases (re-download latest versions)")
	formatFlag := flag.String("format", "simple", "Output format: simple, csv, json, tsv")
	countryDBFlag := flag.String("country-db", countryDBPath, "Path to country database")
	asnDBFlag := flag.String("asn-db", asnDBPath, "Path to ASN database")
	noHeaderFlag := flag.Bool("H", false, "Skip CSV/TSV header row")
	flag.Parse()

	// Use flag paths if provided
	countryDBPath = *countryDBFlag
	asnDBPath = *asnDBFlag

	if *downloadFlag || *updateFlag {
		if err := downloadDatabases(); err != nil {
			fmt.Fprintf(os.Stderr, "Error downloading databases: %v\n", err)
			os.Exit(1)
		}
		if *updateFlag {
			fmt.Fprintln(os.Stderr, "All databases updated successfully!")
		} else {
			fmt.Fprintln(os.Stderr, "All databases downloaded successfully!")
		}
		return
	}

	// Open databases
	countryDB, err := maxminddb.Open(countryDBPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening country database: %v\n", err)
		fmt.Fprintf(os.Stderr, "Download databases with: %s --download\n", os.Args[0])
		os.Exit(1)
	}
	defer countryDB.Close()

	asnDB, err := maxminddb.Open(asnDBPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening ASN database: %v\n", err)
		os.Exit(1)
	}
	defer asnDB.Close()

	// Print header for CSV/TSV
	if (*formatFlag == "csv" || *formatFlag == "tsv") && !*noHeaderFlag {
		delim := ","
		if *formatFlag == "tsv" {
			delim = "\t"
		}
		fmt.Printf("ip%sasn%sas_name%sas_org%scountry_code%scountry_name%scontinent_code\n",
			delim, delim, delim, delim, delim, delim)
	}

	// Set up signal handling for Ctrl+C
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Read IPs from stdin with streaming (4KB buffer, line-by-line processing)
	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF {
			if len(line) > 0 {
				ip := strings.TrimSpace(string(line))
				if ip != "" && !strings.HasPrefix(ip, "#") {
					processIP(countryDB, asnDB, ip, *formatFlag)
				}
			}
			break
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading stdin: %v\n", err)
			os.Exit(1)
		}

		ip := strings.TrimSpace(string(line))
		if ip != "" && !strings.HasPrefix(ip, "#") {
			processIP(countryDB, asnDB, ip, *formatFlag)
		}
	}

	// Print summary on exit
	printSummary()
}

func processIP(countryDB, asnDB *maxminddb.Reader, ipStr string, format string) {
	result, err := lookupIP(countryDB, asnDB, ipStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error looking up %s: %v\n", ipStr, err)
		return
	}
	fmt.Println(formatResult(result, format))

	// Track AS stats
	totalHits++
	if result.ASN != "" {
		key := result.ASN
		if _, exists := asStats[key]; !exists {
			asStats[key] = &ASStats{
				ASN:  result.ASN,
				Name: result.ASName,
				Org:  result.ASOrg,
			}
		}
		asStats[key].Count++
	}
}

func downloadDatabases() error {
	dbDir := filepath.Dir(countryDBPath)
	if err := os.MkdirAll(dbDir, 0755); err != nil {
		return fmt.Errorf("creating directory: %w", err)
	}

	// Create HTTP client that follows redirects
	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}

	for name, url := range dbURLs {
		dest := countryDBPath
		if name == "asn" {
			dest = asnDBPath
		}

		fmt.Fprintf(os.Stderr, "Downloading %s...\n", filepath.Base(dest))

		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return fmt.Errorf("creating request: %w", err)
		}
		req.Header.Set("User-Agent", userAgent)

		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("downloading %s: %w", name, err)
		}

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("downloading %s: HTTP %s", name, resp.Status)
		}

		out, err := os.Create(dest)
		if err != nil {
			resp.Body.Close()
			return fmt.Errorf("creating file: %w", err)
		}

		written, err := io.Copy(out, resp.Body)
		out.Close()
		resp.Body.Close()

		if err != nil {
			return fmt.Errorf("writing file: %w", err)
		}

		fmt.Fprintf(os.Stderr, "Downloaded %s (%d bytes)\n", filepath.Base(dest), written)
	}

	return nil
}

func lookupIP(countryDB, asnDB *maxminddb.Reader, ipStr string) (*LookupResult, error) {
	ip, err := netip.ParseAddr(ipStr)
	if err != nil {
		return nil, fmt.Errorf("invalid IP address: %w", err)
	}

	result := &LookupResult{
		IP: ipStr,
	}

	// Look up country info
	var country CountryRecord
	if r := countryDB.Lookup(ip); r.Found() {
		if err := r.Decode(&country); err == nil {
			result.CountryCode = country.CountryCode
			result.CountryName = country.CountryName
			result.ContinentCode = country.ContinentCode
		}
	}

	// Look up ASN info
	var asn ASNRecord
	if r := asnDB.Lookup(ip); r.Found() {
		if err := r.Decode(&asn); err == nil {
			result.ASN = asn.ASN
			result.ASName = asn.Name
			result.ASOrg = asn.Org
			result.ASDomain = asn.Domain
		}
	}

	return result, nil
}

func formatResult(r *LookupResult, format string) string {
	switch format {
	case "json":
		data, err := json.Marshal(r)
		if err != nil {
			return fmt.Sprintf(`{"error": "failed to marshal result: %v"}`, err)
		}
		return string(data)
	case "csv":
		return fmt.Sprintf("%s,%s,%s,%s,%s,%s,%s",
			r.IP, r.ASN, r.ASName, r.ASOrg, r.CountryCode, r.CountryName, r.ContinentCode)
	case "tsv":
		return fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s\t%s",
			r.IP, r.ASN, r.ASName, r.ASOrg, r.CountryCode, r.CountryName, r.ContinentCode)
	default: // simple
		asStr := "AS: unknown"
		if r.ASN != "" {
			asStr = fmt.Sprintf("AS: AS%s", r.ASN)
			if r.ASName != "" {
				asStr += fmt.Sprintf(" (%s)", r.ASName)
			}
		}

		countryStr := "Country: unknown"
		if r.CountryName != "" {
			countryStr = fmt.Sprintf("Country: %s (%s)", r.CountryName, r.CountryCode)
		}

		return fmt.Sprintf("%s | %s | %s", r.IP, asStr, countryStr)
	}
}

func printSummary() {
	if totalHits == 0 {
		return
	}

	// Only show summary if stdout is a terminal (not piped/redirected)
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		return
	}

	// Convert map to slice for sorting
	var stats []*ASStats
	for _, s := range asStats {
		stats = append(stats, s)
	}

	// Sort by count (descending)
	sort.Slice(stats, func(i, j int) bool {
		return stats[i].Count > stats[j].Count
	})

	// Limit to top 10
	maxDisplay := 10
	if len(stats) < maxDisplay {
		maxDisplay = len(stats)
	}
	stats = stats[:maxDisplay]

	// Print summary
	fmt.Fprintln(os.Stderr, "\n=== AS Summary (top 10) ===")
	fmt.Fprintf(os.Stderr, "Total IPs processed: %d\n\n", totalHits)
	fmt.Fprintf(os.Stderr, "%-12s %8s %8s  %s\n", "ASN", "Hits", "%", "Organization")
	fmt.Fprintln(os.Stderr, strings.Repeat("-", 70))

	for _, s := range stats {
		pct := float64(s.Count) / float64(totalHits) * 100
		name := s.Name
		if name == "" {
			name = s.Org
		}
		if name == "" {
			name = "unknown"
		}
		fmt.Fprintf(os.Stderr, "AS%-10s %8d %7.1f%%  %s\n", s.ASN, s.Count, pct, name)
	}
}
