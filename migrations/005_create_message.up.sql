CREATE TYPE message_type_enum AS ENUM (
	'direct',
	'group'
);
 

CREATE TYPE message_status_enum AS ENUM (
	'pending',
	'sent',
	'failed'
);
 
CREATE TABLE messages (
	id				UUID				PRIMARY KEY DEFAULT gen_random_uuid(),
	sender_id		UUID				NOT NULL,
	message_type	message_type_enum	NOT NULL,
	group_id		UUID,
	contact_id		UUID,
	message			VARCHAR(1028)		NOT NULL,
	status			message_status_enum	NOT NULL DEFAULT 'pending',
	sent_at			TIMESTAMPTZ 		NOT NULL,
	created_at		TIMESTAMPTZ 		NOT NULL DEFAULT NOW(),
	
	/*have to yeet messages on sender delete because of not null, doesnt matter that much currently*/
	CONSTRAINT fk_messages_sender_id 
		FOREIGN KEY (sender_id) REFERENCES senders(id) ON DELETE CASCADE,
	CONSTRAINT fk_messages_group_id 
		FOREIGN KEY (group_id) REFERENCES contact_groups(id) ON DELETE SET NULL,
	CONSTRAINT fk_messages_contact_id 
		FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE SET NULL,
	CONSTRAINT ck_messages_recipient
		CHECK (
		(group_id IS NOT NULL AND message_type = 'group') OR
		(contact_id IS NOT NULL AND message_type = 'direct')
		)
);