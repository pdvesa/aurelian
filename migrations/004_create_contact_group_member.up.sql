CREATE TABLE contact_group_members (
	group_id	UUID		NOT NULL,
	contact_id	UUID		NOT NULL,
	created_at	TIMESTAMP	NOT NULL	DEFAULT NOW(),

	PRIMARY KEY (group_id, contact_id),

	CONSTRAINT fk_cgm_group_id 
		FOREIGN KEY (group_id) REFERENCES contact_groups(id) ON DELETE CASCADE,
	CONSTRAINT fk_cgm_contact_id 
		FOREIGN KEY (contact_id) REFERENCES contacts(id) ON DELETE CASCADE
);