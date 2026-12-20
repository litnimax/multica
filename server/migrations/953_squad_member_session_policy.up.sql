ALTER TABLE squad_member
    ADD COLUMN session_policy text NOT NULL DEFAULT 'resume'
    CHECK (session_policy = 'resume' OR (member_type = 'agent' AND session_policy = 'fresh'));
