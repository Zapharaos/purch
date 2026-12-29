package mailin

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

const token = "0123456789abcdef0123456789abcdef"

func TestParseHTMLOrderConfirmation(t *testing.T) {
	raw := "From: Amazon <confirmation@amazon.fr>\r\n" +
		"To: factures+" + token + "@example.com\r\n" +
		"Subject: =?UTF-8?Q?Votre_commande_n=C2=B0_402-1234?=\r\n" +
		"Date: Tue, 20 Oct 2026 10:00:00 +0200\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=windows-1252\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n\r\n" +
		"<html><head><style>p{}</style></head><body><p>Merci !</p><table><tr><td>Casque</td><td>279,00 =80</td></tr></table></body></html>\r\n"
	p, err := parse(strings.NewReader(raw), 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.subject != "Votre commande n° 402-1234" {
		t.Errorf("subject = %q", p.subject)
	}
	if !strings.Contains(p.text, "Casque | 279,00 €") || strings.Contains(p.text, "p{}") {
		t.Errorf("text = %q (charset decoded, tables flattened, styles dropped)", p.text)
	}
	if len(p.files) != 0 {
		t.Errorf("files = %d, want 0", len(p.files))
	}
	if m := tokenPattern.FindStringSubmatch(strings.Join(p.recipients, ",")); len(m) != 2 || m[1] != token {
		t.Errorf("token not found in %v", p.recipients)
	}
}

func TestParseForwardedMessageWithPDF(t *testing.T) {
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"))
	inner := "From: Fnac <noreply@fnac.com>\r\n" +
		"Subject: Votre facture\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=inner\r\n\r\n" +
		"--inner\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nCommande FNAC-9 : merci.\r\n" +
		"--inner\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"facture.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + pdf + "\r\n--inner--\r\n"
	outer := "From: Moi <moi@example.org>\r\n" +
		"To: someone@example.org\r\n" +
		"Delivered-To: factures+" + token + "@example.com\r\n" +
		"Subject: Fwd: Votre facture\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=outer\r\n\r\n" +
		"--outer\r\nContent-Type: text/plain\r\n\r\nPour Purch\r\n" +
		"--outer\r\nContent-Type: message/rfc822\r\nContent-Disposition: attachment\r\n\r\n" + inner + "\r\n--outer--\r\n"

	p, err := parse(bytes.NewReader([]byte(outer)), 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(p.files) != 1 || p.files[0].name != "facture.pdf" || p.files[0].mime != "application/pdf" {
		t.Fatalf("files = %+v, want the forwarded PDF (type sniffed from octet-stream)", p.files)
	}
	if !strings.Contains(p.text, "Commande FNAC-9") {
		t.Errorf("forwarded text missing: %q", p.text)
	}
	if m := tokenPattern.FindStringSubmatch(strings.Join(p.recipients, ",")); len(m) != 2 {
		t.Errorf("Delivered-To token not found in %v", p.recipients)
	}
}
