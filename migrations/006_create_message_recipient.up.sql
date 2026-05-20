CREATE TYPE recipient_status_enum AS ENUM (
	'pending',
	'sent',
	'failed'
);

CREATE TABLE message_recipients (
	id					UUID 					PRIMARY KEY DEFAULT gen_random_uuid(),
	message_id			UUID 					NOT NULL,
	group_id			UUID,
	contact_id			UUID,
	phone_number		VARCHAR(30)				NOT NULL,
	status				recipient_status_enum	NOT NULL DEFAULT 'pending',
	provider_name		VARCHAR(255),
	provider_message_id	VARCHAR(1028),
	error_message		VARCHAR(1028),
	sent_at				TIMESTAMPTZ,
	created_at 			TIMESTAMPTZ				NOT NULL DEFAULT NOW(),
	
	CONSTRAINT	fk_message_recipients_message_id 
		FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE
);
 