---
name: new-spec
description: Starts a new feature spec. Creates specs/<feature>/requirements.md from the project template and interviews the user to fill it. Use when the user wants to start, define or specify a new feature. Does not write design, tasks or code.
---

# New feature spec

1. Get the feature name (kebab-case) from the user's message. If missing, ask.
2. If specs/<feature>/ already exists, stop and ask.
3. Look at FR numbers in specs/*/requirements.md and use the next unused hundred block (e.g. FR-301).
4. Copy assets/requirements-template.md to specs/<feature>/requirements.md.
5. Ask the user one question at a time: goal, in scope, out of scope, requirements.
6. Rewrite each requirement as a testable MUST statement; show the rewrite and get approval.
7. Propose at least one Given/When/Then acceptance criterion per requirement.
8. Put undecided points under Open questions. Do not decide for the user.
9. Stop. Do not create design.md, tasks.md or code.