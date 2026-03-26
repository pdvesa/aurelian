CREATE TABLE senders (
	id			UUID			PRIMARY KEY	DEFAULT gen_random_uuid(),
	name		VARCHAR(255)	NOT NULL,
	phonenumber	VARCHAR(30),
	secret_hash	VARCHAR(255)	NOT NULL,
	created_at	TIMESTAMP		NOT NULL	DEFAULT NOW()
);