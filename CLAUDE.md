# License compliance and intellectual property

HelioDash is dual-licensed: `AGPL-3.0-only` and a separate commercial license
(`LICENSE`, `COMMERCIAL.md`, `NOTICE`). Everything in it must be fit for both,
so code under a copyleft license cannot go in, even one compatible with the
AGPL. Follow these rules for all code and every dependency.

1. **Original implementation only**
   - Never reproduce verbatim code blocks, non-trivial algorithms or specific
     implementations from third-party repositories, Stack Overflow or
     proprietary code, whether read or memorized.
   - Write implementations of our own, fitted to this project's architecture,
     types and naming.
   - Take register addresses and protocol facts from the vendor's documents
     (`docs/reference/README.md`) or measurements on a device. Do not copy
     another project's profile, its descriptions or its structure.

2. **Origin of public patterns**
   - When a task needs a well-known external algorithm, standard or protocol
     (cryptographic primitives, parsers, RFCs) and the code will closely
     mirror a public implementation, name the origin and its license before
     writing it, so that it can be reviewed.
   - Record the origin where it lasts: in a comment at the code or in the
     commit message.

3. **Dependencies**
   - Verify the license of a new package, and of what it brings in, before
     adding or suggesting it.
   - **Allowed** in the binary, the web panel and the images' own files: MIT,
     BSD-2-Clause, BSD-3-Clause, ISC, Apache-2.0, EDL-1.0, Unlicense, CC0-1.0.
     Of a choice of licenses, use the allowed one, as EDL-1.0 for
     `paho.mqtt.golang`.
   - **Forbidden** there: GPL, AGPL and LGPL of any version, which the
     commercial license could not cover; SSPL, BUSL, Commons Clause, CC BY-NC;
     proprietary or unlicensed packages.
   - Anything else, such as MPL-2.0, EPL-2.0 or CC BY: ask first.
   - Do not add a dependency for what under 30 lines of our own code do
     cleanly.
   - After a change of dependencies or of the Go version, regenerate the
     license texts; CI checks that they are current:

     ```bash
     sh scripts/third-party-licenses.sh > LICENSES/THIRD_PARTY.txt
     ```

4. **Notices**
   - A new source file starts with the header the others have:

     ```text
     SPDX-License-Identifier: AGPL-3.0-only
     Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.
     ```

   - Keep the notices of `SPDG/srne-inverter-to-mqtt` (Apache-2.0) in the
     files that come from it, and `NOTICE` and `LICENSES/` whole.

5. **Changes a person can review**
   - Do not generate large files in one pass. Build small functions, and keep
     interfaces and types apart from their implementation.
   - Split a feature into commits that can each be read and verified.
