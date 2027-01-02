# 0057. Maintain users, groups, and the court's own roles in the workspace

- Status: Accepted
- Date: 2026-12-27
- Extends [ADR 0014](0014-workspace-roles-in-configuration.md) and [ADR 0030](0030-external-reader-service-appearances-and-enrollment.md)

## Context

Accounts had commands but no screen. Groups and roles were seeded by migration. A court that wanted a role between two existing ones had to change the role file and deploy.

## Decision

1. **User Admin is a menu of the workspace** with three views: Users, User groups, and Roles. Views and commands are granted by the role file like any others. Only `system_admin` has them now. Giving them to another role is an edit of its `views` and `commands`.
2. **Everything is stored on the primary, through the write path.** `account.*`, `group.*`, and `role.*` are queued, audited commands. `access_change` keeps what each one changed, for the record's change list. A form sends the revision it showed, and a stale one is rejected.
3. **The role file's roles are built in.** They cannot be changed from the workspace. The court's own roles are rows of `workspace_role`, each one role as the file writes it. A new one starts as a copy, and the same validator checks both. A role name in the file wins over a row.
4. **One answer to "may this user do this".** `internal/access` joins the file and the table. The processor rejects, at commit, any workspace command the sender's roles do not have. The API refuses reads that only hidden views make. `/me` carries the definitions of the custom roles held, because the generated page knows only the file's.
5. **Only a System Admin may give, change, or take away a role that administers the system:** `system_admin`, any role with a User Admin command, and the service roles `account_manager` and `configuration_manager`. One active System Admin always remains, and nobody takes the role from themselves. These commands run one at a time.
6. **Accounts are never deleted**, only disabled, because the record names them. A group with messages and a role in use cannot be deleted.

## Consequences

- A few case actions ask for a built-in role by name (`clerk`, `examiner`, `judge`), such as assigning a judge. A copied role shows the command but the commit is rejected. A person who needs those holds the built-in role too, for example through a group.
- Field rights of a custom role filter the workspace page and the development server's answers. The production API's own answers are not filtered by field yet, for any role.
- The stand-in server learns the user and roles from the API in a header, so changes apply there too. It has no User Admin of its own.
- The public demo signs anyone in as the System Admin, so any visitor to it can use User Admin.
