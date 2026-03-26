CREATE TABLE contacts (
	id			UUID			PRIMARY KEY	DEFAULT gen_random_uuid(),
	name		VARCHAR(255)	NOT NULL,
	number		VARCHAR(30)		NOT NULL,
	created_at	TIMESTAMP		NOT NULL	DEFAULT NOW()
);