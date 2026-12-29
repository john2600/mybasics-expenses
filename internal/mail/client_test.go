package mail

import (
	"strings"
	"testing"
)

func TestStripHTML_Basic(t *testing.T) {
	input := `<p>Hola <b>mundo</b></p>`
	got := stripHTML(input)
	if !strings.Contains(got, "Hola") || !strings.Contains(got, "mundo") {
		t.Errorf("expected plain text, got %q", got)
	}
}

func TestStripHTML_Entities(t *testing.T) {
	input := `<p>Compraste &amp; pagaste &lt;100&gt;</p>`
	got := stripHTML(input)
	if !strings.Contains(got, "&") || !strings.Contains(got, "<100>") {
		t.Errorf("expected unescaped entities, got %q", got)
	}
}

func TestStripHTML_CollapsesWhitespace(t *testing.T) {
	input := "<p>palabra1</p>\n\n<p>palabra2</p>"
	got := stripHTML(input)
	if strings.Contains(got, "\n") {
		t.Errorf("expected no newlines, got %q", got)
	}
	if !strings.Contains(got, "palabra1") || !strings.Contains(got, "palabra2") {
		t.Errorf("expected both words, got %q", got)
	}
}

func TestExtractTextBody_PlainText(t *testing.T) {
	raw := "From: test@test.com\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nBancolombia: Compraste $20.395,00 en FARMATODO"
	got, err := extractTextBody(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got, "FARMATODO") {
		t.Errorf("expected FARMATODO in body, got %q", got)
	}
}

func TestExtractTextBody_HTMLFallback(t *testing.T) {
	raw := "From: test@test.com\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<html><body><p>Bancolombia: Compraste $20.395,00 en <b>FARMATODO CEDRITOS N</b> con tu T.Deb *6889, el 12/04/2026 a las 08:36.</p></body></html>"
	got, err := extractTextBody(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got, "FARMATODO CEDRITOS N") {
		t.Errorf("expected FARMATODO in html fallback, got %q", got)
	}
	if strings.Contains(got, "<b>") || strings.Contains(got, "</b>") {
		t.Errorf("expected no HTML tags, got %q", got)
	}
}

func TestExtractTextBody_PrefersPlainOverHTML(t *testing.T) {
	raw := "From: test@test.com\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=\"boundary\"\r\n\r\n--boundary\r\nContent-Type: text/plain; charset=utf-8\r\n\r\ntexto plano\r\n--boundary\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>texto html</p>\r\n--boundary--"
	got, err := extractTextBody(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "texto plano" {
		t.Errorf("expected plain text to take priority, got %q", got)
	}
}

func TestExtractRawText_HTML(t *testing.T) {
	raw := "<html><body><p>Bancolombia: Compraste $20.395,00 en FARMATODO CEDRITOS N con tu T.Deb *6889, el 12/04/2026 a las 08:36.</p></body></html>"
	got := extractRawText(raw)
	if !strings.Contains(got, "FARMATODO CEDRITOS N") {
		t.Errorf("expected transaction text, got %q", got)
	}
	if strings.Contains(got, "<p>") {
		t.Errorf("expected no HTML tags, got %q", got)
	}
}

func TestExtractRawText_PlainFallback(t *testing.T) {
	raw := "Bancolombia: Compraste $20.395,00 en FARMATODO CEDRITOS N con tu T.Deb *6889"
	got := extractRawText(raw)
	if !strings.Contains(got, "FARMATODO") {
		t.Errorf("expected plain text, got %q", got)
	}
}

func TestExtractTextBody_Empty(t *testing.T) {
	raw := "From: test@test.com\r\nMIME-Version: 1.0\r\nContent-Type: application/pdf\r\n\r\n"
	got, err := extractTextBody(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty body, got %q", got)
	}
}
