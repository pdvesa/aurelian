CREATE TABLE senders (
	id			UUID			PRIMARY KEY	DEFAULT gen_random_uuid(),
	name		VARCHAR(255)	NOT NULL,
	phonenumber	VARCHAR(30),	NOT NULL,
	secret_hash	VARCHAR(255)	NOT NULL,
	created_at	TIMESTAMPTZ		NOT NULL	DEFAULT NOW()
);

INSERT INTO senders (id, name, phonenumber, secret_hash, created_at)
SELECT
	'11111111-1111-1111-1111-111111111111',
	'Default',
	'+358123456789',
	'notrealhash64base',
	NOW()
WHERE NOT EXISTS (
    SELECT 1 FROM senders WHERE id = '11111111-1111-1111-1111-111111111111'
);