CREATE TABLE message_recipients (
	id					UUID 					PRIMARY KEY DEFAULT gen_random_uuid(),
	message_id			UUID 					NOT NULL,
	group_id			UUID,
	contact_id			UUID,
	phone_number		VARCHAR(30)				NOT NULL,
	status				TEXT					NOT NULL DEFAULT 'pending',
	provider_name		VARCHAR(255),
	provider_message_id	VARCHAR(1028),
	error_message		VARCHAR(1028),
	sent_at				TIMESTAMPTZ,
	attempts			INT						NOT NULL DEFAULT 0,
	next_attempt_at		TIMESTAMPTZ				NOT NULL DEFAULT NOW(),
	claimed_at			TIMESTAMPTZ,
	created_at 			TIMESTAMPTZ				NOT NULL DEFAULT NOW(),
	
	CONSTRAINT	fk_message_recipients_message_id 
		FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE,

	-- TEXT with a list instead of an enum: values can be added or removed in a normal
	-- transaction (owner, 2026-12-18)
	CONSTRAINT chk_message_recipients_status
		CHECK (status IN ('pending', 'sending', 'sent', 'failed')),

	-- claimed_at is set exactly while a worker sends the row (D07 design §8)
	CONSTRAINT chk_message_recipients_claim
		CHECK ((status = 'sending') = (claimed_at IS NOT NULL))
);

CREATE INDEX idx_message_recipients_due
	ON message_recipients (next_attempt_at) WHERE status = 'pending';
CREATE INDEX idx_message_recipients_claimed
	ON message_recipients (claimed_at) WHERE status = 'sending';
CREATE INDEX idx_message_recipients_message_id
	ON message_recipients (message_id);
