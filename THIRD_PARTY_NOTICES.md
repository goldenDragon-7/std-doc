# Third-Party Notices & License Manifest

This document provides the complete third-party attribution and license manifest for **std-doc**, covering:

1. All **21 compiled Go dependencies** declared in [`go/go.mod`](go/go.mod) and linked into the `stddoc` binary (`go list -deps ./cmd/stddoc`), plus indirect module entries in `go/go.mod`.
2. All **vendored JavaScript, CSS, and font assets** bundled in [`go/stddoc-lib/`](go/stddoc-lib/) (including `codraw-bundle.js`, `svg-pan-zoom.min.js`, `flint-chart`, and `feedback.{js,css}`).
3. **Full license texts and required attribution notices** for non-MIT licenses (Apache-2.0, MPL-2.0, FreeType License, BSD-2-Clause, BSD-3-Clause, ISC, SIL OFL 1.1, and Google Go PATENTS grants).

---

## 1. Compiled Go Dependencies (`go/go.mod`)

Audited against `go list -deps ./cmd/stddoc` and verified against the module cache (`go env GOMODCACHE`).

### Direct Dependencies

| Module | Version | License | Copyright / Holder | Notes |
|---|---|---|---|---|
| `github.com/evanw/esbuild` | `v0.28.2` | MIT | Copyright (c) 2020 Evan Wallace | Used by `stddoc bundle-codraw` |
| `golang.org/x/net` | `v0.35.0` | BSD-3-Clause + PATENTS | Copyright 2009 The Go Authors | Standard Go subrepo |
| `oss.terrastruct.com/d2` | `v0.7.1` | MPL-2.0 | Copyright 2022 Terrastruct Inc. | Unmodified Go module; source at <https://github.com/terrastruct/d2> |

### Indirect Compiled Dependencies

| Module | Version | License | Copyright / Holder | Notes |
|---|---|---|---|---|
| `github.com/PuerkitoBio/goquery` | `v1.10.0` | BSD-3-Clause | Copyright (c) 2012-2021, Martin Angers & Contributors | |
| `github.com/alecthomas/chroma/v2` | `v2.14.0` | MIT | Copyright (C) 2017 Alec Thomas | |
| `github.com/andybalholm/cascadia` | `v1.3.2` | BSD-2-Clause | Copyright (c) 2011 Andy Balholm | |
| `github.com/dlclark/regexp2` | `v1.11.4` | MIT | Copyright (c) Doug Clark | |
| `github.com/dop251/goja` | `v0.0.0-20240927123429-241b342198c2` | MIT | Copyright (c) 2016 Dmitry Panov; Copyright (c) 2012 Robert Krimen | |
| `github.com/go-sourcemap/sourcemap` | `v2.1.4+incompatible` | BSD-2-Clause | Copyright (c) 2016 The github.com/go-sourcemap/sourcemap Contributors | |
| `github.com/golang/freetype` | `v0.0.0-20170609003504-e2365dfdc4a0` | **FTL** (dual FTL / GPLv2+; **FTL elected**) | Copyright 1996-2002, 2006 David Turner, Robert Wilhelm, Werner Lemberg; Freetype-Go Authors (Google Inc. et al.) | Explicitly electing FTL, not GPLv2+. See required FTL credit below. |
| `github.com/google/pprof` | `v0.0.0-20240927180334-d43a67379298` | Apache-2.0 | Google Inc. | Full Apache-2.0 license text below. |
| `github.com/lucasb-eyer/go-colorful` | `v1.2.0` | MIT | Copyright (c) 2013 Lucas Beyer | |
| `github.com/mazznoer/csscolorparser` | `v0.1.5` | MIT | Copyright (c) 2020 Nor Khasyatillah | |
| `github.com/rivo/uniseg` | `v0.4.7` | MIT | Copyright (c) 2019 Oliver Kuederle | |
| `github.com/yuin/goldmark` | `v1.7.4` | MIT | Copyright (c) 2019 Yusuke Inuzuka | |
| `golang.org/x/exp` | `v0.0.0-20240909161429-701f63a606c0` | BSD-3-Clause + PATENTS | Copyright 2009 The Go Authors | |
| `golang.org/x/image` | `v0.20.0` | BSD-3-Clause + PATENTS | Copyright 2009 The Go Authors | |
| `golang.org/x/sys` | `v0.30.0` | BSD-3-Clause + PATENTS | Copyright 2009 The Go Authors | |
| `golang.org/x/text` | `v0.22.0` | BSD-3-Clause + PATENTS | Copyright 2009 The Go Authors | |
| `golang.org/x/xerrors` | `v0.0.0-20240903120638-7835f813f4da` | BSD-3-Clause + PATENTS | Copyright 2019 The Go Authors | |
| `oss.terrastruct.com/util-go` | `v0.0.0-20250213174338-243d8661088a` | ISC | Copyright (c) 2022 Terrastruct Inc. | Full ISC text below. |

*Note on `go/go.mod` indirect entry not linked into `./cmd/stddoc`:* `github.com/andybalholm/brotli` (`v1.2.0`, MIT, Copyright (c) 2009, 2010, 2013-2016 by the Brotli Authors) appears in `go.mod` as an indirect module dependency but is not linked into the `stddoc` binary.

---

## 2. Vendored Client Libraries, Canvas Bundle & Assets

### Core Interactive Runtime (`go/stddoc-lib/lib/` & `go/pkg/stddocserve/embedded_lib/`)

| Asset | Version | License | Author / Origin | Location |
|---|---|---|---|---|
| `make-pages-interactive` (derived) | — | MIT | Paras Chopra (<https://github.com/paraschopra/make-pages-interactive>) | `feedback.js`, `feedback.css` |
| `svg-pan-zoom` | `3.6.1` | BSD-2-Clause | Andrea Leofreddi & Anders Riutta (<https://github.com/ariutta/svg-pan-zoom>) | `vendor/svg-pan-zoom.min.js` |

### Flint Chart Authoring (`go/stddoc-lib/flint/bake/`)

| Asset | Version | License | Author / Origin | Notes |
|---|---|---|---|---|
| `flint-chart` | `0.2.2` | MIT | Microsoft Corporation (<https://github.com/microsoft/flint-chart>) | Vendored at `go/stddoc-lib/flint/bake/vendor/flint-chart/` |
| `vega` / `vega-lite` | `^5.30.0` / `^5.21.0` | BSD-3-Clause | UW Interactive Data Lab | Optional peer dependencies for live bake; NOT bundled in the `stddoc` binary |

### Co-Draw Bundle (`go/stddoc-lib/lib/codraw/vendor/codraw-bundle.js`)

Generated via `esbuild` from `go/stddoc-lib/lib/codraw/codraw-glue.js` (MIT) and `@excalidraw/excalidraw@0.18.1` + React 18:

| Package | Version | License | Copyright / Notes |
|---|---|---|---|
| `@excalidraw/excalidraw` | `0.18.1` | MIT | Excalidraw Contributors |
| `react` | `18.3.1` | MIT | Meta Platforms, Inc. and affiliates |
| `react-dom` | `18.3.1` | MIT | Meta Platforms, Inc. and affiliates |
| `scheduler` | `0.23.x` | MIT | Meta Platforms, Inc. and affiliates |
| `roughjs` | `4.x` | MIT | Preet Shihn |
| `jotai` | `2.x` | MIT | Daishi Kato |
| `@radix-ui/*` | `1.x` | MIT | WorkOS / Radix UI Contributors |
| `mermaid` | `11.x` | MIT | Knut Sveidqvist and Mermaid Contributors |
| `cytoscape` | `3.x` | MIT | Cytoscape Consortium |
| `DOMPurify` | `3.4.14` | **Apache-2.0** (dual Apache-2.0 / MPL-2.0; **Apache-2.0 elected**) | Cure53. Upstream MPL-2.0 / Apache-2.0 source: <https://github.com/cure53/DOMPurify> |
| `pako` | `2.0.3` | MIT / Zlib | Vitaly Puzrin, Andrey Tupitsin, Jean-loup Gailly, Mark Adler |
| `fonteditor-core` | `2.4.0` | MIT | kekee000 / Baidu EFE |
| `harfbuzzjs` | `0.3.6` | MIT + Apache-2.0 | HarfBuzz Contributors / Ebrahim Byagowi |
| `pica` | `9.x` | MIT | Vitaly Puzrin |
| `image-blob-reduce` | `3.0.1` | MIT | Vitaly Puzrin |
| `object-assign` | `4.x` | MIT | Sindre Sorhus |
| `lodash-es` | `4.x` | MIT | JS Foundation and other contributors |
| `use-sync-external-store` | `1.x` | MIT | Meta Platforms, Inc. and affiliates |

### Bundled Excalidraw Fonts (`go/stddoc-lib/lib/codraw/vendor/excalidraw-0.18.1/fonts/`)

All four bundled WOFF2 font families are licensed under the **SIL Open Font License 1.1** (full license text in [`go/stddoc-lib/lib/codraw/vendor/excalidraw-0.18.1/fonts/OFL-1.1.txt`](go/stddoc-lib/lib/codraw/vendor/excalidraw-0.18.1/fonts/OFL-1.1.txt)):

| Font Family | Files | Copyright Holder | License |
|---|---|---|---|
| `Assistant` | `Assistant-{Regular,Medium,SemiBold,Bold}.woff2` | The Assistant Project Authors | SIL OFL 1.1 |
| `Cascadia Code` | `CascadiaCode-Regular.woff2` | Microsoft Corporation | SIL OFL 1.1 |
| `Excalifont` | `Excalifont-Regular-*.woff2` | The Excalidraw Authors | SIL OFL 1.1 |
| `Virgil` | `Virgil-Regular.woff2` | The Excalidraw Authors | SIL OFL 1.1 |

---

## 3. License Texts & Required Notices

### FreeType License (FTL) — `github.com/golang/freetype`

`github.com/golang/freetype` is dual-licensed under the FreeType License (FTL) or GPLv2+. **std-doc explicitly elects the FreeType License (FTL)** and includes the required credit below:

> Portions of this software are copyright (c) The FreeType Project (www.freetype.org). All rights reserved.

```text
                    The FreeType Project LICENSE
                    ----------------------------

                            2006-Jan-27

                    Copyright 1996-2002, 2006 by
          David Turner, Robert Wilhelm, and Werner Lemberg

Introduction
============

  The FreeType Project is distributed in several archive packages;
  some of them may contain, in addition to the FreeType font engine,
  various tools and contributions which rely on, or relate to, the
  FreeType Project.

  This license applies to all files found in such packages, and
  which do not fall under their own explicit license. The license
  affects thus the FreeType font engine, the test programs,
  documentation and makefiles, at the very least.

  This license was inspired by the BSD, Artistic, and IJG
  (Independent JPEG Group) licenses, which all encourage inclusion
  and use of free software in commercial and freeware products
  alike. As a consequence, its main points are that:

    o We don't promise that this software works. However, we will be
      interested in any kind of bug reports. (`as is' distribution)

    o You can use this software for whatever you want, in parts or
      full form, without having to pay us. (`royalty-free' usage)

    o You may not pretend that you wrote this software. If you use
      it, or only parts of it, in a program, you must acknowledge
      somewhere in your documentation that you have used the
      FreeType code. (`credits')

  We specifically permit and encourage the inclusion of this
  software, with or without modifications, in commercial products.
  We disclaim all warranties covering The FreeType Project and
  assume no liability related to The FreeType Project.

Legal Terms
===========

0. Definitions
--------------

  Throughout this license, the terms `package', `FreeType Project',
  and `FreeType archive' refer to the set of files originally
  distributed by the authors (David Turner, Robert Wilhelm, and
  Werner Lemberg) as the `FreeType Project', be they named as alpha,
  beta or final release.

  `You' refers to the licensee, or person using the project, where
  `using' is a generic term including compiling the project's source
  code as well as linking it to form a `program' or `executable'.
  This program is referred to as `a program using the FreeType
  engine'.

  This license applies to all files distributed in the original
  FreeType Project, including all source code, binaries and
  documentation, unless otherwise stated in the file in its
  original, unmodified form as distributed in the original archive.
  If you are unsure whether or not a particular file is covered by
  this license, you must contact us to verify this.

  The FreeType Project is copyright (C) 1996-2000 by David Turner,
  Robert Wilhelm, and Werner Lemberg. All rights reserved except as
  specified below.

1. No Warranty
--------------

  THE FREETYPE PROJECT IS PROVIDED `AS IS' WITHOUT WARRANTY OF ANY
  KIND, EITHER EXPRESS OR IMPLIED, INCLUDING, BUT NOT LIMITED TO,
  WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR
  PURPOSE. IN NO EVENT WILL ANY OF THE AUTHORS OR COPYRIGHT HOLDERS
  BE LIABLE FOR ANY DAMAGES CAUSED BY THE USE OR THE INABILITY TO
  USE, OF THE FREETYPE PROJECT.

2. Redistribution
-----------------

  This license grants a worldwide, royalty-free, perpetual and
  irrevocable right and license to use, execute, perform, compile,
  display, copy, create derivative works of, distribute and
  sublicense the FreeType Project (in both source and object code
  forms) and derivative works thereof for any purpose; and to
  authorize others to exercise some or all of the rights granted
  herein, subject to the following conditions:

    o Redistribution of source code must retain this license file
      (`FTL.TXT') unaltered; any additions, deletions or changes to
      the original files must be clearly indicated in accompanying
      documentation. The copyright notices of the unaltered,
      original files must be preserved in all copies of source
      files.

    o Redistribution in binary form must provide a disclaimer that
      states that the software is based in part of the work of the
      FreeType Team, in the distribution documentation. We also
      encourage you to put an URL to the FreeType web page in your
      documentation, though this isn't mandatory.

  These conditions apply to any software derived from or based on
  the FreeType Project, not just the unmodified files. If you use
  our work, you must acknowledge us. However, no fee need be paid
  to us.

3. Advertising
--------------

  Neither the FreeType authors and contributors nor you shall use
  the name of the other for commercial, advertising, or promotional
  purposes without specific prior written permission.

  We suggest, but do not require, that you use one or more of the
  following phrases to refer to this software in your documentation
  or advertising materials: `FreeType Project', `FreeType Engine',
  `FreeType library', or `FreeType Distribution'.

  As you have not signed this license, you are not required to
  accept it. However, as the FreeType Project is copyrighted
  material, only this license, or another one contracted with the
  authors, grants you the right to use, distribute, and modify it.
  Therefore, by using, distributing, or modifying the FreeType
  Project, you indicate that you understand and accept all the terms
  of this license.

4. Contacts
-----------

  There are two mailing lists related to FreeType:

    o freetype@nongnu.org
    o freetype-devel@nongnu.org

  Our home page can be found at http://www.freetype.org
```

---

### Mozilla Public License Version 2.0 (MPL-2.0) — `oss.terrastruct.com/d2`

`oss.terrastruct.com/d2` (`v0.7.1`, Copyright 2022 Terrastruct Inc.) is licensed under the Mozilla Public License, Version 2.0 (<https://mozilla.org/MPL/2.0/>). Unmodified source code for D2 is available from the upstream repository at <https://github.com/terrastruct/d2>.

*(DOMPurify v3.4.14 is dual-licensed under Apache-2.0 or MPL-2.0; std-doc elects Apache-2.0. Upstream source is available at <https://github.com/cure53/DOMPurify>.)*

---

### Apache License, Version 2.0 — `github.com/google/pprof`, `DOMPurify`, `harfbuzzjs`

```text
                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/

   TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION

   1. Definitions.

      "License" shall mean the terms and conditions for use, reproduction,
      and distribution as defined by Sections 1 through 9 of this document.

      "Licensor" shall mean the copyright owner or entity authorized by
      the copyright owner that is granting the License.

      "Legal Entity" shall mean the union of the acting entity and all
      other entities that control, are controlled by, or are under common
      control with that entity. For the purposes of this definition,
      "control" means (i) the power, direct or indirect, to cause the
      direction or management of such entity, whether by contract or
      otherwise, or (ii) ownership of fifty percent (50%) or more of the
      outstanding shares, or (iii) beneficial ownership of such entity.

      "You" (or "Your") shall mean an individual or Legal Entity
      exercising permissions granted by this License.

      "Source" form shall mean the preferred form for making modifications,
      including but not limited to software source code, documentation
      source, and configuration files.

      "Object" form shall mean any form resulting from mechanical
      transformation or translation of a Source form, including but
      not limited to compiled object code, generated documentation,
      and conversions to other media types.

      "Work" shall mean the work of authorship, whether in Source or
      Object form, made available under the License, as indicated by a
      copyright notice that is included in or attached to the work
      (an example is provided in the Appendix below).

      "Derivative Works" shall mean any work, whether in Source or Object
      form, that is based on (or derived from) the Work and for which the
      editorial revisions, annotations, elaborations, or other modifications
      represent, as a whole, an original work of authorship. For the purposes
      of this License, Derivative Works shall not include works that remain
      separable from, or merely link (or bind by name) to the interfaces of,
      the Work and Derivative Works thereof.

      "Contribution" shall mean any work of authorship, including
      the original version of the Work and any modifications or additions
      to that Work or Derivative Works thereof, that is intentionally
      submitted to Licensor for inclusion in the Work by the copyright owner
      or by an individual or Legal Entity authorized to submit on behalf of
      the copyright owner. For the purposes of this definition, "submitted"
      means any form of electronic, verbal, or written communication sent
      to the Licensor or its representatives, including but not limited to
      communication on electronic mailing lists, source code control systems,
      and issue tracking systems that are managed by, or on behalf of, the
      Licensor for the purpose of discussing and improving the Work, but
      excluding communication that is conspicuously marked or otherwise
      designated in writing by the copyright owner as "Not a Contribution."

      "Contributor" shall mean Licensor and any individual or Legal Entity
      on behalf of whom a Contribution has been received by Licensor and
      subsequently incorporated within the Work.

   2. Grant of Copyright License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      copyright license to reproduce, prepare Derivative Works of,
      publicly display, publicly perform, sublicense, and distribute the
      Work and such Derivative Works in Source or Object form.

   3. Grant of Patent License. Subject to the terms and conditions of
      this License, each Contributor hereby grants to You a perpetual,
      worldwide, non-exclusive, no-charge, royalty-free, irrevocable
      (except as stated in this section) patent license to make, have made,
      use, offer to sell, sell, import, and otherwise transfer the Work,
      where such license applies only to those patent claims licensable
      by such Contributor that are necessarily infringed by their
      Contribution(s) alone or by combination of their Contribution(s)
      with the Work to which such Contribution(s) was submitted. If You
      institute patent litigation against any entity (including a
      cross-claim or counterclaim in a lawsuit) alleging that the Work
      or a Contribution incorporated within the Work constitutes direct
      or contributory patent infringement, then any patent licenses
      granted to You under this License for that Work shall terminate
      as of the date such litigation is filed.

   4. Redistribution. You may reproduce and distribute copies of the
      Work or Derivative Works thereof in any medium, with or without
      modifications, and in Source or Object form, provided that You
      meet the following conditions:

      (a) You must give any other recipients of the Work or
          Derivative Works a copy of this License; and

      (b) You must cause any modified files to carry prominent notices
          stating that You changed the files; and

      (c) You must retain, in the Source form of any Derivative Works
          that You distribute, all copyright, patent, trademark, and
          attribution notices from the Source form of the Work,
          excluding those notices that do not pertain to any part of
          the Derivative Works; and

      (d) If the Work includes a "NOTICE" text file as part of its
          distribution, then any Derivative Works that You distribute must
          include a readable copy of the attribution notices contained
          within such NOTICE file, excluding those notices that do not
          pertain to any part of the Derivative Works, in at least one
          of the following places: within a NOTICE text file distributed
          as part of the Derivative Works; within the Source form or
          documentation, if provided along with the Derivative Works; or,
          within a display generated by the Derivative Works, if and
          wherever such third-party notices normally appear. The contents
          of the NOTICE file are for informational purposes only and
          do not modify the License. You may add Your own copyright
          notice to Your modifications and may provide additional
          or different license terms and conditions for use,
          reproduction, or distribution of Your modifications, or
          for any such Derivative Works as a whole, provided Your use,
          reproduction, or distribution of the Work otherwise complies
          with the conditions stated in this License.

   5. Submission of Contributions. Unless You explicitly state otherwise,
      any Contribution intentionally submitted for inclusion in the Work
      by You to the Licensor shall be under the terms and conditions of
      this License, without any additional terms or conditions.
      Notwithstanding the above, nothing herein shall supersede or modify
      the terms of any separate license agreement you may have executed
      with Licensor regarding such Contributions.

   6. Trademarks. This License does not grant permission to use the trade
      names, trademarks, service marks, or product names of the Licensor,
      except as required for reasonable and customary use in describing the
      origin of the Work and reproducing the content of the NOTICE file.

   7. Disclaimer of Warranty. Unless required by applicable law or
      agreed to in writing, Licensor provides the Work (and each
      Contributor provides its Contributions) on an "AS IS" BASIS,
      WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or
      implied, including, without limitation, any warranties or conditions
      of TITLE, NON-INFRINGEMENT, MERCHANTABILITY, or FITNESS FOR A
      PARTICULAR PURPOSE. You are solely responsible for determining the
      appropriateness of using or redistributing the Work and assume any
      risks associated with Your exercise of permissions under this License.

   8. Limitation of Liability. In no event and under no legal theory,
      whether in tort (including negligence), contract, or otherwise,
      unless required by applicable law (such as deliberate factual
      misrepresentation) or agreed to in writing, shall any Contributor be
      liable to You for damages, including any direct, indirect, special,
      incidental, or consequential damages of any character arising as a
      result of this License or out of the use or inability to use the
      Work (including but not limited to damages for loss of goodwill,
      work stoppage, computer failure or malfunction, or any and all
      other commercial damages or losses), even if such Contributor
      has been advised of the possibility of such damages.

   9. Accepting Warranty or Additional Liability. While redistributing
      the Work or Derivative Works thereof, You may choose to offer,
      and charge a fee for, acceptance of support, warranty, indemnity,
      or other liability obligations and/or rights consistent with this
      License. However, in accepting such obligations, You may act only
      on Your own behalf and on Your sole responsibility, not on behalf
      of any other Contributor, and only if You agree to indemnify,
      defend, and hold each Contributor harmless for any liability
      incurred by, or claims asserted against, such Contributor by reason
      of your accepting any such warranty or additional liability.
```

---

### BSD 2-Clause License — `svg-pan-zoom`, `cascadia`, `sourcemap`

```text
Copyright (c) 2009-2010 Andrea Leofreddi (svg-pan-zoom)
Copyright (c) 2013-2019 Anders Riutta (svg-pan-zoom)
Copyright (c) 2011 Andy Balholm (cascadia)
Copyright (c) 2016 The github.com/go-sourcemap/sourcemap Contributors

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this
   list of conditions and the following disclaimer.
2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE
LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR
CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF
SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS
INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN
CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE)
ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
POSSIBILITY OF SUCH DAMAGE.
```

---

### BSD 3-Clause License — `golang.org/x/*`, `goquery`, optional `vega` / `vega-lite`

```text
Copyright (c) 2009, 2019 The Go Authors (golang.org/x/*)
Copyright (c) 2012-2021 Martin Angers & Contributors (github.com/PuerkitoBio/goquery)
Copyright (c) University of Washington Interactive Data Lab (optional vega / vega-lite)

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this
   list of conditions and the following disclaimer.
2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution.
3. Neither the name of the copyright holder nor the names of its contributors
   may be used to endorse or promote products derived from this software
   without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE
LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR
CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF
SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS
INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN
CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE)
ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
POSSIBILITY OF SUCH DAMAGE.
```

The `golang.org/x/*` packages additionally include the Go project's Additional IP Rights Grant (`PATENTS`), granting a perpetual, worldwide, non-exclusive, no-charge, royalty-free patent license subject to defensive termination upon patent litigation.

---

### ISC License — `oss.terrastruct.com/util-go`

```text
Copyright (c) 2022 Terrastruct Inc. info@terrastruct.com

Permission to use, copy, modify, and distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
