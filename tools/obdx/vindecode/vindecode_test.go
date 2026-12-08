package vindecode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPatternKeepsOnlyTheModelFacts(t *testing.T) {
	p, err := Pattern("kmhdh4ae8eu123456")
	if err != nil || p != "KMHDH4AE*E*******" {
		t.Fatalf("%q %v", p, err)
	}
	// Nothing that tells cars of one model apart may be in what is sent: check digit, plant and serial.
	if strings.Contains(p, "8EU") || strings.Contains(p, "123456") {
		t.Fatalf("individual part leaked: %q", p)
	}
	if u, _ := URL("KMHDH4AE8EU123456"); !strings.HasSuffix(u, "KMHDH4AE*E*******?format=json") {
		t.Fatalf("url %q", u)
	}
	for _, bad := range []string{"", "KMHDH4AE8EU12345", "KMHDH4AE8EU12345O"} {
		if _, err := Pattern(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

const sample = `{"Count":1,"Message":"Results returned successfully","Results":[{"Make":"HYUNDAI","Model":"Elantra","ModelYear":"2014","Trim":"","BodyClass":"Sedan/Saloon","DisplacementL":"1.8","FuelTypePrimary":"Gasoline","ErrorCode":"6"}]}`

func TestParse(t *testing.T) {
	i, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if i.Name() != "2014 Hyundai Elantra" || i.Engine != "1.8 L gasoline" || i.Body != "Sedan/Saloon" {
		t.Fatalf("%+v %q", i, i.Name())
	}
	if _, err := Parse([]byte(`{"Results":[{"Make":"","Model":""}]}`)); err == nil {
		t.Fatal("an empty decode must be an error")
	}
	if _, err := Parse([]byte(`<html>`)); err == nil {
		t.Fatal("not JSON must be an error")
	}
	if got := nice("BMW"); got != "BMW" {
		t.Fatal(got)
	}
}

func TestLookupSendsOnlyThePattern(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.RequestURI()
		w.Write([]byte(sample))
	}))
	defer srv.Close()
	i, err := Lookup(context.Background(), nil, srv.URL+"/", "KMHDH4AE8EU123456")
	if err != nil || i.Model != "Elantra" {
		t.Fatalf("%+v %v", i, err)
	}
	if path != "/KMHDH4AE*E*******?format=json" {
		t.Fatalf("request was %q", path)
	}
}
