package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/userconsent"
)

// UserConsentRepository - entity.UserConsentRepository on ent.
type UserConsentRepository struct {
	client *generated.Client
}

// NewUserConsentRepository creates a UserConsentRepository.
func NewUserConsentRepository(db *sql.DB) *UserConsentRepository {
	return &UserConsentRepository{client: clientFor(db)}
}

// Add - see entity.UserConsentRepository.Add.
func (r *UserConsentRepository) Add(ctx context.Context, consents []entity.UserConsent) error {
	if len(consents) == 0 {
		return nil
	}
	client := GetClient(ctx, r.client)
	creates := make([]*generated.UserConsentCreate, len(consents))
	for i, c := range consents {
		creates[i] = client.UserConsent.Create().
			SetUserID(c.UserID).
			SetConsentID(c.ConsentID).
			SetVersion(c.Version).
			SetLabel(c.Label).
			SetURL(c.URL).
			SetSource(c.Source).
			SetIP(c.IP).
			SetAcceptedAt(c.AcceptedAt)
	}
	if err := client.UserConsent.CreateBulk(creates...).Exec(ctx); err != nil {
		return fmt.Errorf("saving the consents of user %d: %w", consents[0].UserID, err)
	}
	return nil
}

// ByUser - see entity.UserConsentRepository.ByUser.
func (r *UserConsentRepository) ByUser(ctx context.Context, userID int) ([]entity.UserConsent, error) {
	rows, err := GetClient(ctx, r.client).UserConsent.Query().
		Where(userconsent.UserID(userID)).
		Order(generated.Desc(userconsent.FieldAcceptedAt), generated.Desc(userconsent.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading the consents of user %d: %w", userID, err)
	}
	out := make([]entity.UserConsent, len(rows))
	for i, row := range rows {
		out[i] = entity.UserConsent{
			ID:         row.ID,
			UserID:     row.UserID,
			ConsentID:  row.ConsentID,
			Version:    row.Version,
			Label:      row.Label,
			URL:        row.URL,
			Source:     row.Source,
			IP:         row.IP,
			AcceptedAt: row.AcceptedAt,
		}
	}
	return out, nil
}
