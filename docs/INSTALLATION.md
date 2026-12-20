# Installation

## Build from source

Use Go 1.27.5 or newer. From a checkout of this repository, run:

```sh
go build ./cmd/kuberoottrace
./kuberoottrace version
./kuberoottrace help
```

The native Windows filename is `kuberoottrace.exe`. From PowerShell, run `.\kuberoottrace.exe version`.

Use `go install ./cmd/kuberoottrace` to place the executable in `GOBIN`, or in `GOPATH/bin` when `GOBIN` is unset. Add that directory to your shell's PATH. Fetch Go module dependencies during build setup if you need to build later in a restricted environment.

## Candidate archives

Use a candidate archive matching your operating system and CPU architecture. Compare its SHA-256 checksum with the adjacent checksum file before extracting. Archives contain the CLI, README and license.

Run `kuberoottrace demo` to verify the binary without a cluster. It prints synthetic findings and exits `1`. See the [troubleshooting guide](TROUBLESHOOTING.md) for live access and permissions.
