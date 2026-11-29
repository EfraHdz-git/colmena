package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCrawlFollowsRelevantLinksAndHonorsRobots(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "User-agent: *\nDisallow: /privado\n")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><body><h1>Colegio Ejemplo</h1><script>var x="no@leer.mx"</script>
		<a href="/contacto">Contacto</a> <a href="/privado/admisiones">Admisiones</a>
		<a href="/blog/receta">Receta</a> <a href="mailto:Info@Colegio.MX?subject=hola">Escríbenos</a>
		<a href="tel:+523312345678">Llámanos</a></body></html>`)
	})
	mux.HandleFunc("/contacto", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<p>Directora: Mtra. Ana López. Correo: direccion@colegio.mx</p>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	site, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(site.Pages) != 2 {
		t.Fatalf("pages = %d, want 2 (home + contacto)", len(site.Pages))
	}
	if strings.Contains(site.Pages[0].Text, "no@leer.mx") {
		t.Error("script content leaked into text")
	}
	want := map[string]bool{"info@colegio.mx": true, "direccion@colegio.mx": true}
	for _, e := range site.Emails {
		delete(want, e)
	}
	if len(want) != 0 {
		t.Errorf("missing emails %v in %v", want, site.Emails)
	}
	if len(site.Denied) != 1 || site.Denied[0] != "/privado/admisiones" {
		t.Errorf("robots.txt not honored: denied=%v", site.Denied)
	}
	if len(site.Phones) != 1 {
		t.Errorf("phones = %v", site.Phones)
	}
}

func TestFindEmailsSkipsImages(t *testing.T) {
	got := FindEmails("logo@2x.png contacto@escuela.edu.mx. ver user@example.com")
	if len(got) != 1 || got[0] != "contacto@escuela.edu.mx" {
		t.Errorf("FindEmails = %v", got)
	}
}
