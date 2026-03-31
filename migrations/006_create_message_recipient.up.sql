CREATE TYPE recipient_status_enum AS ENUM (
	'pending',
	'sent',
	'failed'
);

/*internet told me that separate recipient table will be helpful in future, my brain is not there yet*/
 
CREATE TABLE message_recipients (
	id					UUID 					PRIMARY KEY DEFAULT gen_random_uuid(),
	message_id			UUID 					NOT NULL,
	phone_number		VARCHAR(30)				NOT NULL,
	status				recipient_status_enum	NOT NULL DEFAULT 'pending',
	provider_name		VARCHAR(255),
	provider_message_id	VARCHAR(255),
	error_message		VARCHAR(1028),
	sent_at				TIMESTAMPTZ,
	created_at 			TIMESTAMPTZ				NOT NULL DEFAULT NOW(),
	
	CONSTRAINT	fk_message_recipients_message_id 
		FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE
);
 