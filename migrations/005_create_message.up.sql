/*aggregate for all children*/
CREATE TYPE message_status_enum AS ENUM (
	'pending',
	'sent',
	'failed'
);
 
CREATE TABLE messages (
	id				UUID				PRIMARY KEY DEFAULT gen_random_uuid(),
	sender_id		UUID				NOT NULL,
	body			VARCHAR(1028)		NOT NULL,
	status			message_status_enum	NOT NULL DEFAULT 'pending',
	created_at		TIMESTAMPTZ 		NOT NULL DEFAULT NOW(),
	
	/*have to yeet messages on sender delete because of not null, doesnt matter that much currently*/
	CONSTRAINT fk_messages_sender_id 
		FOREIGN KEY (sender_id) REFERENCES senders(id) ON DELETE CASCADE,
);