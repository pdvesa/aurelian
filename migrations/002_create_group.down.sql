CREATE TABLE contact_groups (
	id			UUID			PRIMARY KEY	DEFAULT gen_random_uuid(),
	sender_id	UUID			NOT NULL	REFERENCES senders(id),
	name		VARCHAR(255)	NOT NULL,
	created_at	TIMESTAMP		NOT NULL	DEFAULT NOW()
);