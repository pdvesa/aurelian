package sms

import (
	"aurelian/internal/logging"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Old send path, replaced by repository.go and deleted in D07 slice 5.
type legacyRepository interface {
	getContacts(ctx context.Context, ids []uuid.UUID) ([]LegacyContactDTO, error)
	getGroupContacts(ctx context.Context, groupIDs []uuid.UUID) ([]LegacyGroupContactDTO, error)
	createMessage(ctx context.Context, senderID uuid.UUID, body string) (LegacyMessage, error)
	createRecipients(ctx context.Context, messageID uuid.UUID, recipients []LegacyRecipientDTO) ([]LegacyRecipientDTO, error)
	updateRecipient(ctx context.Context, id uuid.UUID, status, errMsg, providerName, providerMessageID string) error
	getSenderNumber(ctx context.Context, senderID uuid.UUID) (string, error)
	// updateMessage()
} // check consistent naming

type LegacyPGXRepository struct {
	db  *pgxpool.Pool
	log logging.Logger
}

type LegacyMessage struct {
	ID        uuid.UUID `json:"id"`
	SenderID  uuid.UUID `json:"sender_id"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type LegacyContact struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Number    string    `json:"number"`
	CreatedAt time.Time `json:"created_at"`
} // having these be defined in here and contacts would eventually be annoying, if contacts change
// think something better

type LegacyGroup struct {
	ID        uuid.UUID `json:"id"`
	SenderID  uuid.UUID `json:"sender_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type LegacyRecipient struct {
	ID        uuid.UUID
	MessageID uuid.UUID
	GroupID   uuid.UUID
	ContactID uuid.UUID
	Number    string
	Status    string
	CreatedAt time.Time
} // not even complete

type LegacyContactDTO struct {
	ContactID uuid.UUID
	Number    string
} // check consistent naming
// if this style where rows are separate from DTO i dont need to export these or insides

type LegacyGroupContactDTO struct {
	ContactID uuid.UUID
	GroupID   uuid.UUID
	Number    string
} // check consistent naming

type LegacyRecipientDTO struct {
	RecipientID uuid.UUID
	ContactID   uuid.UUID
	Number      string
} // naming consistency and what we return from repo layer in other packages (i think whole row)
// i think these should maybe be in separate file for shared structs (service uses this)
// currently dont even have real recipient row data structure MONKE

func NewLegacyPGXRepository(db *pgxpool.Pool, log logging.Logger) legacyRepository {
	if db == nil || log == nil {
		panic("no nils please")
	}
	return &LegacyPGXRepository{
		db:  db,
		log: log,
	}
}

func (repo *LegacyPGXRepository) getContacts(ctx context.Context, ids []uuid.UUID) ([]LegacyContactDTO, error) {
	const query = `
		SELECT id, name, number, created_at
		FROM contacts
		WHERE id = ANY($1)`

	rows, err := repo.db.Query(ctx,
		query,
		ids, //$1
	)
	if err != nil {
		return nil, fmt.Errorf("getContacts: %w", err)
	}
	defer rows.Close()

	// could change other packages to pre alloc but kinda eh with my use
	contacts := make([]LegacyContactDTO, 0, len(ids))
	for rows.Next() {
		var contact LegacyContact
		err = rows.Scan(
			&contact.ID,
			&contact.Name,
			&contact.Number,
			&contact.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("getContacts: %w", err)
		}
		// dont know if it is better to only pull what i need or pull everything and do like this
		contacts = append(contacts, LegacyContactDTO{
			ContactID: contact.ID,
			Number:    contact.Number,
		})
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("getContacts: %w", err)
	}

	return contacts, nil
}

func (repo *LegacyPGXRepository) getGroupContacts(ctx context.Context, groupIDs []uuid.UUID) ([]LegacyGroupContactDTO, error) {
	const query = `
		SELECT c.id, c.name, c.number, c.created_at
		FROM contacts c
		JOIN contact_group_members cgm ON c.id = cgm.contact_id
		WHERE cgm.group_id = ANY($1)`

	rows, err := repo.db.Query(ctx,
		query,
		groupIDs, //$1
	)
	if err != nil {
		return nil, fmt.Errorf("getGroupContacts: %w", err)
	}
	defer rows.Close()

	// change to contact and in service + migr
	contacts := make([]LegacyGroupContactDTO, 0, len(groupIDs))
	for rows.Next() {
		var contact LegacyContact
		err = rows.Scan(
			&contact.ID,
			&contact.Name,
			&contact.Number,
			&contact.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("getGroupContacts: %w", err)
		}
		contacts = append(contacts, LegacyGroupContactDTO{
			ContactID: contact.ID,
			GroupID:   uuid.Nil, // who knows or cares
			Number:    contact.Number,
		})
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("getGroupContacts: %w", err)
	}

	return contacts, nil
}

func (repo *LegacyPGXRepository) createMessage(ctx context.Context, senderID uuid.UUID, body string) (LegacyMessage, error) {
	// maybe dont query defaults at all, at least pending could be dropped (or use the variable definition)
	const query = `
		INSERT INTO messages (id, sender_id, body, status, created_at)
		VALUES ($1, $2, $3, 'pending', NOW())
		RETURNING id, sender_id, body, status, created_at`

	var msg LegacyMessage
	err := repo.db.QueryRow(ctx,
		query,
		uuid.New(), //$1
		senderID,   //$2
		body,       //$3
	).Scan(
		&msg.ID,
		&msg.SenderID,
		&msg.Body,
		&msg.Status,
		&msg.CreatedAt,
	)
	if err != nil {
		return LegacyMessage{}, fmt.Errorf("createMessage: %w", err)
	}

	return msg, nil
}

func (repo *LegacyPGXRepository) createRecipients(ctx context.Context, messageID uuid.UUID, recipients []LegacyRecipientDTO) ([]LegacyRecipientDTO, error) {
	// same as prev func
	const query = `
		INSERT INTO message_recipients (id, message_id, group_id, contact_id, phone_number, status, created_at)
		VALUES ($1, $2, $3, $4, $5, 'pending', NOW())
		RETURNING id, message_id, group_id, contact_id, phone_number, status, created_at`

	batch := &pgx.Batch{}
	for _, r := range recipients {
		batch.Queue(query,
			uuid.New(),  //$1 doublecheck
			messageID,   //$2
			uuid.Nil,    //$3
			r.ContactID, //$4
			r.Number,    //$5
		)
	}

	results := repo.db.SendBatch(ctx, batch)
	defer results.Close()

	output := make([]LegacyRecipientDTO, 0, len(recipients))
	for range recipients {
		var recipient LegacyRecipient
		err := results.QueryRow().Scan(
			&recipient.ID,
			&recipient.MessageID,
			&recipient.GroupID,
			&recipient.ContactID,
			&recipient.Number,
			&recipient.Status,
			&recipient.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("createRecipients: %w", err)
		}
		output = append(output, LegacyRecipientDTO{
			RecipientID: recipient.ID,
			ContactID:   recipient.ContactID,
			Number:      recipient.Number,
		})
	}

	return output, nil
}

// will get rewritten
func (repo *LegacyPGXRepository) updateRecipient(ctx context.Context, id uuid.UUID, status, errMsg, providerName, providerMessageID string) error {
	// could do some magic here to decide if sent is stamped or not, idc
	const query = `
		UPDATE message_recipients
		SET status = $2,
			error_message = NULLIF($3, ''),
			provider_name = $4,
			provider_message_id = NULLIF($5, ''),
			sent_at = CASE WHEN $2 = 'sent' THEN NOW() ELSE NULL END
		WHERE id = $1`

	ct, err := repo.db.Exec(ctx,
		query,
		id,                //$1
		status,            //$2
		errMsg,            //$3
		providerName,      //$4
		providerMessageID, //$5
	)
	if err != nil {
		return fmt.Errorf("updateRecipient: %w", err)
	}

	if ct.RowsAffected() == 0 {
		return fmt.Errorf("updateRecipient: %w", pgx.ErrNoRows)
	}

	return nil
}

func (repo *LegacyPGXRepository) getSenderNumber(ctx context.Context, senderID uuid.UUID) (string, error) {
	const query = `
		SELECT phonenumber
		FROM senders
		WHERE id = $1`

	var number string
	err := repo.db.QueryRow(ctx,
		query,
		senderID, //$1
	).Scan(
		&number,
	)
	if err != nil {
		return "", fmt.Errorf("getSenderNumber: %w", err)
	}

	return number, nil
}
