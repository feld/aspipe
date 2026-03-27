# aspipe

IP address to ASN and country lookup tool. Reads IPs from stdin, outputs AS number, organization, and country information.

Uses MMDB databases from [iplocate/ip-address-databases](https://github.com/iplocate/ip-address-databases) (CC BY-SA 4.0).

## Quick Start

```bash
# Build
go build -o aspipe

# Download databases (required first time)
./aspipe --download

# Update databases (refresh to latest versions)
./aspipe --update

# Look up IPs
echo "8.8.8.8" | ./aspipe
echo "1.1.1.1" | ./aspipe

# Multiple IPs
cat <<EOF | ./aspipe
8.8.8.8
1.1.1.1
203.0.113.1
EOF

# Note: If you experience buffering issues, use stdbuf to force line buffering.                   │
# This may be needed for other commands in the pipeline (e.g., awk):                   │
some-command | stdbuf -oL awk '{print $2}' | ./aspipe

# Different output formats
echo "8.8.8.8" | ./aspipe --format json
echo "8.8.8.8" | ./aspipe --format csv
```

## Usage

```
./aspipe [options]

Options:
  --download          Download required databases
  --update            Update/refresh databases (re-download latest versions)
  --format FORMAT     Output format: simple (default), csv, json, tsv
  --country-db PATH   Path to country database (default: ~/.ipblocker/dbs/ip-to-country.mmdb)
  --asn-db PATH       Path to ASN database (default: ~/.ipblocker/dbs/ip-to-asn.mmdb)
  -H                  Skip CSV/TSV header row
```

## Output Formats

### simple (default)
```
8.8.8.8 | AS: AS15169 (GOOGLE) | Country: United States (US)
```

### csv
```
ip,asn,as_name,as_org,country_code,country_name,continent_code
8.8.8.8,15169,GOOGLE,Google LLC,US,United States,NA
```

### json
```json
{"ip":"8.8.8.8","asn":"15169","as_name":"GOOGLE","as_org":"Google LLC","country_code":"US","country_name":"United States","continent_code":"NA"}
```

## Database Attribution

The database files are from [IPLocate.io](https://github.com/iplocate/ip-address-databases) and are licensed under **CC BY-SA 4.0**. 

When using this tool or redistributing the databases, you must:
- Credit IPLocate.io with a link to their repository
- Share any derivative databases under the same license

## License

This code is released under the MIT license.
