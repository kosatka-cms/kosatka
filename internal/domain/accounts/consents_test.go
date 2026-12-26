package accounts

import (
	"errors"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

var testConsents = []entity.RegistrationConsent{
	{ID: "pd", Label: "I give my [consent to the processing of personal data]", URL: "/consent", Required: true, Version: 3},
	{ID: "news", Label: "Send me the newsletter", Version: 1},
}

func TestMissingConsents(t *testing.T) {
	if got := MissingConsents(testConsents, nil); len(got) != 1 || got[0].ID != "pd" {
		t.Errorf("none ticked: %+v", got)
	}
	if got := MissingConsents(testConsents, []string{"news"}); len(got) != 1 {
		t.Errorf("only the optional one: %+v", got)
	}
	if got := MissingConsents(testConsents, []string{"pd"}); len(got) != 0 {
		t.Errorf("the required one ticked: %+v", got)
	}
	if got := MissingConsents(nil, nil); len(got) != 0 {
		t.Errorf("no consents asked: %+v", got)
	}
}

func TestGivenConsents(t *testing.T) {
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	got := GivenConsents(testConsents, []string{"pd", "unknown"}, 7, entity.ConsentSourceRegister, "192.0.2.10", at)
	want := entity.UserConsent{UserID: 7, ConsentID: "pd", Version: 3, Label: "I give my consent to the processing of personal data",
		URL: "/consent", Source: entity.ConsentSourceRegister, IP: "192.0.2.10", AcceptedAt: at}
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseConsentRows(t *testing.T) {
	got, err := ParseConsentRows([]ConsentRow{
		{ID: "pd", Label: "  I give my [consent]  ", URL: " /consent ", Version: "2", Required: true},
		// No text: the row is removed.
		{ID: "old", Label: "   ", URL: "/old"},
		// A new row: a key of its own, version 1.
		{Label: "Send me the newsletter", Version: "0"},
		// A key that can't be one (or is another row's) - a new one.
		{ID: "pd", Label: "Another", Version: "x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	if got[0] != (entity.RegistrationConsent{ID: "pd", Label: "I give my [consent]", URL: "/consent", Required: true, Version: 2}) {
		t.Errorf("kept row: %+v", got[0])
	}
	if got[1].ID == "" || got[1].ID == "pd" || got[1].Version != 1 || got[1].Required {
		t.Errorf("new row: %+v", got[1])
	}
	if got[2].ID == "pd" || got[2].ID == got[1].ID || got[2].Version != 1 {
		t.Errorf("a repeated key: %+v", got[2])
	}

	var badURL ErrConsentURL
	if _, err := ParseConsentRows([]ConsentRow{{Label: "Terms", URL: "//evil.example"}}); !errors.As(err, &badURL) || badURL.URL != "//evil.example" {
		t.Errorf("a host-relative address: %v", err)
	}
	// A removed row's address isn't checked.
	if got, err := ParseConsentRows([]ConsentRow{{URL: "javascript:alert(1)"}}); err != nil || len(got) != 0 {
		t.Errorf("an empty row: %+v %v", got, err)
	}
	rows := make([]ConsentRow, entity.MaxRegistrationConsents+5)
	for i := range rows {
		rows[i] = ConsentRow{Label: "Consent"}
	}
	if got, _ := ParseConsentRows(rows); len(got) != entity.MaxRegistrationConsents {
		t.Errorf("%d consents kept, the limit is %d", len(got), entity.MaxRegistrationConsents)
	}
}
