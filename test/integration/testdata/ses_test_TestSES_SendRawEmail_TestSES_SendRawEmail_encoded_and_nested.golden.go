{
  "body": "テスト",
  "destination": [
    "to@example.com",
    "cc@example.com"
  ],
  "htmlBody": "\u003cp\u003ecafé\u003c/p\u003e",
  "rawData": "From: Sender \u003cencoded@ses.example.com\u003e\r\nTo: =?ISO-2022-JP?B?GyRCJUYlOSVIGyhC?= \u003cto@example.com\u003e\r\nCc: =?UTF-8?B?44GC?= \u003ccc@example.com\u003e\r\nSubject: =?ISO-2022-JP?B?GyRCJUYlOSVIGyhC?=\r\nContent-Type: multipart/mixed; boundary=outer\r\n\r\n--outer\r\nContent-Type: multipart/alternative; boundary=inner\r\n\r\n--inner\r\nContent-Type: text/plain; charset=ISO-2022-JP\r\nContent-Transfer-Encoding: 7bit\r\n\r\n\u001b$B%F%9%H\u001b(B\r\n--inner\r\nContent-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n\u003cp\u003ecaf=C3=A9\u003c/p\u003e\r\n--inner--\r\n--outer\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=note.txt\r\nContent-Transfer-Encoding: base64\r\n\r\nQVRUQUNIRUQ=\r\n--outer--\r\n",
  "source": "encoded@ses.example.com",
  "subject": "テスト"
}