// SPDX-FileCopyrightText: 2026 许强 (Xu Qiang)
// SPDX-License-Identifier: LicenseRef-Xirang-Free-Use-1.0

package releaseinfo

import (
	"fmt"
	"io"
	"runtime/debug"
)

// Revision is set by release builds; Go build information remains the development fallback.
var Revision = ""
var Version = "development"

const Rights = "Copyright © 2026 许强 (Xu Qiang). LicenseRef-Xirang-Free-Use-1.0. Free internal use; unauthorized redistribution and white-label resale require written authorization. Historical licenses, third-party rights, and lawful security research remain unaffected. Consult the LICENSE applicable to this version."

func Write(w io.Writer) {
	rev := Revision
	if rev == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					rev = setting.Value
				}
			}
		}
	}
	if rev == "" {
		rev = "unknown"
	}
	fmt.Fprintf(w, "Xirang %s\nRevision: %s\n%s\n", Version, rev, Rights)
}
