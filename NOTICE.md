# Notices

This product uses third-party components. Each component is licensed
under its own terms.

## Permissive licenses

| Component | Version | License | Copyright | License file, if copied |
| :--- | :--- | :--- | :--- | :--- |
| PCRE2, compiled into the Linux and macOS binaries | 10.49 | BSD-3-Clause WITH PCRE2-exception | Copyright (c) 1997-2007 University of Cambridge, Copyright (c) 2007-2024 Philip Hazel, Copyright (c) 2010-2024 Zoltan Herczeg for the JIT support | [LICENSES/pcre2-LICENCE.md](LICENSES/pcre2-LICENCE.md) |
| sljit, the JIT compiler shipped with PCRE2 | with PCRE2 10.49 | BSD-2-Clause | Copyright Zoltan Herczeg | [LICENSES/sljit-LICENSE.txt](LICENSES/sljit-LICENSE.txt) |
| regexp2/v2, in the Windows binaries | v2.14.0 | MIT | Copyright (c) Doug Clark | `LICENSES/regexp2-LICENSE.txt` |
| Go standard library and runtime, in every binary | 1.27.5 | BSD-3-Clause | Copyright 2009 The Go Authors | `LICENSES/go-LICENSE.txt` |
| musl C library, linked statically into the Linux binaries by zig | from zig 0.17.1 | MIT | Copyright (c) 2005-2020 Rich Felker, et al. | `LICENSES/musl-COPYRIGHT.txt` |
| zig compiler-rt, linked into the Linux binaries | 0.17.1 | MIT | Copyright (c) Zig contributors | `LICENSES/zig-LICENSE.txt` |
| Vale, prefilter and Aho-Corasick code adapted in the checker source | 3.30.0 | MIT | Copyright (c) 2016 Joseph Kato | [LICENSES/vale-LICENSE.txt](LICENSES/vale-LICENSE.txt) |
| Go MCP SDK, `github.com/modelcontextprotocol/go-sdk`, in `go/mcp` | 1.9.1 | Apache-2.0, with parts still MIT | Copyright The Go MCP SDK Authors | `LICENSES/go-sdk-LICENSE.txt` |
| jsonschema-go, used by the Go MCP SDK | 0.4.3 | MIT | Copyright (c) 2025 JSON Schema Go Project Authors | `LICENSES/jsonschema-go-LICENSE.txt` |
| segmentio/encoding, used by the Go MCP SDK | 0.5.4 | MIT | Copyright (c) 2019 Segment.io, Inc. | `LICENSES/segmentio-encoding-LICENSE.txt` |
| segmentio/asm, used by segmentio/encoding | 1.1.3 | MIT | Copyright (c) 2021 Segment | `LICENSES/segmentio-asm-LICENSE.txt` |
| uritemplate v3, used by the Go MCP SDK | 3.0.2 | BSD-3-Clause | Copyright (C) 2016, Kohei YOSHIDA | `LICENSES/uritemplate-LICENSE.txt` |
| golang.org/x/oauth2, x/time, x/sync and x/sys, used by the Go MCP SDK | 0.35.0, 0.15.0, 0.25.0 and 0.51.0 | BSD-3-Clause | Copyright 2009 The Go Authors | `LICENSES/go-LICENSE.txt` |
| Inter font | 4.001 | OFL-1.1 | Copyright (c) 2016 The Inter Project Authors | `gapps-brand/assets/fonts/OFL.txt` |

The checker source is in `go/`, a mirror that the private repository regexp-checker hands over together with the binaries. It carries PCRE2 and sljit under `go/pcre2`, which keep their licence files there, and the Vale licence in `go/LICENSE-vale.txt`. The texts are also copied to the folder `LICENSES`. The versions of PCRE2, Go and zig are pinned in `go/versions.env`. Changes to `go/` are made in regexp-checker and handed over, never edited here. The Go modules in `go/go.mod` other than regexp2 are tools of the build and are not linked into the binaries.
