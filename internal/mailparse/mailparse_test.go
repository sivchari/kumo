package mailparse

import (
	"reflect"
	"strings"
	"testing"
)

const (
	plainType = "Content-Type: text/plain"
	hello     = "Hello"
	recipient = "to@example.com"
)

type parseTest struct {
	name    string
	message string
	want    Message
}

// lines joins the lines of a message the way they travel.
func lines(l ...string) string {
	return strings.Join(l, "\r\n")
}

func runParseTests(t *testing.T, tests []parseTest) {
	t.Helper()

	for i := range tests {
		tt := &tests[i]

		t.Run(tt.name, func(t *testing.T) {
			got := Parse([]byte(tt.message))

			// An absent list and an empty one read the same.
			for _, list := range []*[]string{&got.To, &got.Cc, &got.Bcc} {
				if len(*list) == 0 {
					*list = nil
				}
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v\nwant %#v", got, tt.want)
			}
		})
	}
}

func TestParse_Bodies(t *testing.T) {
	const b64 = "Content-Transfer-Encoding: base64"

	runParseTests(t, []parseTest{
		{
			name: "inside nested multiparts, past an attachment",
			message: lines(
				"Content-Type: multipart/mixed; boundary=outer", "",
				"--outer", plainType, "Content-Disposition: attachment; filename=a.txt", "", "attached",
				"--outer", "Content-Type: multipart/alternative; boundary=inner", "",
				"--inner", plainType, "", "text",
				"--inner", "Content-Type: text/html", "", "<p>html</p>",
				"--inner--", "",
				"--outer", plainType, "", "signature",
				"--outer--", "",
			),
			want: Message{Text: "text", HTML: "<p>html</p>"},
		},
		{
			name: "a part without a type is text, other types are not bodies",
			message: lines(
				"Content-Type: multipart/mixed; boundary=sep", "",
				"--sep", "Content-Type: application/pdf", "", "%PDF",
				"--sep", "", hello,
				"--sep--", "",
			),
			want: Message{Text: hello},
		},
		{name: "base64", message: lines(b64, "", "SGVs", "bG8="), want: Message{Text: hello}},
		{
			name: "quoted-printable HTML in Latin-1",
			message: lines(
				"Content-Type: text/html; charset=ISO-8859-1", "Content-Transfer-Encoding: Quoted-Printable", "",
				"<p>caf=E9 =", "au lait</p>",
			),
			want: Message{HTML: "<p>café au lait</p>"},
		},
		{name: "not in its declared encoding", message: lines(b64, "", "not base64!"), want: Message{Text: "not base64!"}},
		{name: "UTF-8 labelled US-ASCII", message: lines(plainType+"; charset=us-ascii", "", "é"), want: Message{Text: "é"}},
	})
}

func TestParse_Headers(t *testing.T) {
	const (
		// "テスト" in ISO-2022-JP, as an encoded word and as it is.
		jisWord = "=?ISO-2022-JP?B?GyRCJUYlOSVIGyhC?="
		jisText = "\x1b$B%F%9%H\x1b(B"
	)

	runParseTests(t, []parseTest{
		{
			name: "encoded words",
			message: lines(
				"From: =?UTF-8?B?44GC?= <from@example.com>",
				"To: =?UTF-8?Q?=C3=A9?= <"+recipient+">, second@example.com",
				"Cc: cc@example.com",
				"Bcc: bcc@example.com",
				// The space between two encoded words is not part of the text.
				"Subject: =?UTF-8?B?44GC?= =?UTF-8?Q?_b?=", "", "",
			),
			want: Message{
				From:    "from@example.com",
				To:      []string{recipient, "second@example.com"},
				Cc:      []string{"cc@example.com"},
				Bcc:     []string{"bcc@example.com"},
				Subject: "あ b",
			},
		},
		{
			name: "ISO-2022-JP",
			message: lines(
				"To: "+jisWord+" <"+recipient+">",
				"Subject: "+jisWord,
				plainType+"; charset=ISO-2022-JP", "",
				jisText,
			),
			want: Message{To: []string{recipient}, Subject: "テスト", Text: "テスト"},
		},
		{
			name: "unknown charset",
			message: lines(
				"To: =?x-unknown?Q?name?= <"+recipient+">",
				plainType+"; charset=x-unknown", "",
				hello,
			),
			want: Message{To: []string{recipient}, Text: hello},
		},
		{name: "a sender that is not an address", message: lines("From: nobody", "", ""), want: Message{From: "nobody"}},
		{name: "no header", message: "not a message"},
	})
}
