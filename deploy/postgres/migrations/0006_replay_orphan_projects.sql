-- Projects whose replay objects remain in object storage after the project
-- row was deleted. The API's retention job records when it first saw each
-- replay/{project_id}/ prefix without a project and deletes the prefix once
-- the project has been missing for seven days in a row. No foreign key: the
-- project no longer exists.
CREATE TABLE replay_orphan_projects (
    project_id uuid PRIMARY KEY,
    first_seen_at timestamptz NOT NULL
);
