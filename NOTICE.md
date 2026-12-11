# Notices

This product uses third-party components. Each component is licensed
under its own terms.

## Permissive licenses

| Component | Version | License | Copyright | License file, if copied |
| :--- | :--- | :--- | :--- | :--- |
| PCRE2, compiled into the Linux and macOS binaries | 10.49 | BSD-3-Clause WITH PCRE2-exception | Copyright (c) 1997-2007 University of Cambridge, Copyright (c) 2007-2024 Philip Hazel, Copyright (c) 2010-2024 Zoltan Herczeg for the JIT support | not copied in this repository |
| sljit, the JIT compiler shipped with PCRE2 | with PCRE2 10.49 | BSD-2-Clause | Copyright Zoltan Herczeg | not copied in this repository |
| regexp2/v2, in the Windows binaries | v2.14.0 | MIT | Copyright (c) Doug Clark | `LICENSES/regexp2-LICENSE.txt` |
| Go standard library and runtime, in every binary | 1.27.5 | BSD-3-Clause | Copyright 2009 The Go Authors | `LICENSES/go-LICENSE.txt` |
| musl C library, linked statically into the Linux binaries by zig | from zig 0.17.1 | MIT | Copyright (c) 2005-2020 Rich Felker, et al. | `LICENSES/musl-COPYRIGHT.txt` |
| zig compiler-rt, linked into the Linux binaries | 0.17.1 | MIT | Copyright (c) Zig contributors | `LICENSES/zig-LICENSE.txt` |
| Vale, prefilter and Aho-Corasick code adapted in the checker source | 3.30.0 | MIT | Copyright (c) 2016 Joseph Kato | not copied in this repository |
| Inter font | 4.001 | OFL-1.1 | Copyright (c) 2016 The Inter Project Authors | `gapps-brand/assets/fonts/OFL.txt` |

The checker source lives in the private repository regexp-checker, which pins the versions of PCRE2, Go and zig.
