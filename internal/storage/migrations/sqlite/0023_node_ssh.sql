-- regulus:reader-min 15
-- The SSH access of a node (docs/node-access.md, "Revision of 2026-12-02"): the
-- key the hub logs in with when an administrator opens a terminal. The node
-- turned the feature on locally and handed its key over through the agent; the
-- hub keeps one row per node. It only adds a table, so the previous release
-- starts on a database that has it (docs/updates.md).
--
-- agent_id is the id of the agent (the built-in agent is "local"). It is not a
-- foreign key: the built-in agent has no row in agents. private_key_enc is the
-- OpenSSH private key encrypted with AES-256-GCM under a key derived from
-- secret.key (the way the two-factor secrets are), tied to the agent id; the
-- API never returns it and the log never holds it. host_key is the node's sshd
-- host key (an OpenSSH public key line), pinned on every session. state is 'on'
-- or 'off'.
CREATE TABLE node_ssh (
    agent_id        TEXT    PRIMARY KEY,
    username        TEXT    NOT NULL,
    public_key      TEXT    NOT NULL,
    private_key_enc TEXT    NOT NULL,
    host_key        TEXT    NOT NULL,
    port            INTEGER NOT NULL DEFAULT 22,
    state           TEXT    NOT NULL CHECK (state IN ('on', 'off')),
    created_at      TEXT    NOT NULL,
    updated_at      TEXT    NOT NULL
) STRICT;
