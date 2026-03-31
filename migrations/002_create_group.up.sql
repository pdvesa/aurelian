CREATE TABLE contact_groups (
	id			UUID			PRIMARY KEY	DEFAULT gen_random_uuid(),
	sender_id	UUID			NOT NULL,
	name		VARCHAR(255)	NOT NULL,
	created_at	TIMESTAMPTZ		NOT NULL	DEFAULT NOW(),

	CONSTRAINT fk_contact_groups_sender_id 
		FOREIGN KEY (sender_id) REFERENCES senders(id) ON DELETE CASCADE
);