{
  "body": "Text part",
  "destination": [
    "to@example.com",
    "cc@example.com",
    "bcc@example.com"
  ],
  "htmlBody": "\u003cp\u003eHTML part\u003c/p\u003e",
  "rawData": "From: Sender \u003cheader@ses.example.com\u003e\r\nTo: To Person \u003cto@example.com\u003e\r\nCc: cc@example.com\r\nBcc: bcc@example.com\r\nSubject: Alternative\r\nContent-Type: multipart/alternative; boundary=sep\r\n\r\n--sep\r\nContent-Type: text/plain\r\n\r\nText part\r\n--sep\r\nContent-Type: text/html\r\n\r\n\u003cp\u003eHTML part\u003c/p\u003e\r\n--sep--\r\n",
  "source": "header@ses.example.com",
  "subject": "Alternative"
}