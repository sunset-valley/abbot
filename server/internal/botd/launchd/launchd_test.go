package launchd

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestPlistIsValidXMLAndEscapes(t *testing.T) {
	p := Plist(Job{Executable: "/Users/a&b/bin/botd", Home: "/Users/a/.bot", Path: "/usr/bin:/opt/homebrew/bin", LogDir: "/Users/a/Library/Logs/botd"})
	var doc struct{ XMLName xml.Name }
	if err := xml.Unmarshal([]byte(p), &doc); err != nil || doc.XMLName.Local != "plist" {
		t.Fatalf("invalid XML: %v\n%s", err, p)
	}
	for _, want := range []string{"/Users/a&amp;b/bin/botd", "<string>run</string>", "/opt/homebrew/bin", "<key>KeepAlive</key>", "botd.log"} {
		if !strings.Contains(p, want) {
			t.Errorf("plist missing %q", want)
		}
	}
}
