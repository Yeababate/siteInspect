# AGENTS.md

## Orchestration Workflow

This repository uses an **Orchestrator (Planner) → Executor** split modeled after Antigravity's orchestrator workflow.

### Model Roles
| Role | Primary Model | Fallback / Alternative | Responsibilities |
| --- | --- | --- | --- |
| **Orchestrator / Planner** | `Gemini Neon` | `Gemini Carbon` (deep architecture/security) | Understand the request, explore high-level architecture, design the implementation plan, break work into scoped tasks, review diffs, and verify final results. |
| **Executor (Implementation & Tests)** | `Gemini Hydrogen` | `Gemini Helium` | Apply code edits, write boilerplate and tests, run build/vet/test commands, and report results back to the orchestrator. |
| **Research / Quick Lookups** | `Gemini Helium` | `Gemini Hydrogen` | Read-only codebase exploration, file discovery, and summarizing existing behavior. |

> **T3 Code note:** Map these same models in **Settings → Threads → Roles & models** (`implementation` / `test` → `Gemini Hydrogen`, `research` → `Gemini Helium`, leaving `architecture` / `review` on the parent `Gemini Neon` thread). If your T3 Code provider uses different model aliases, substitute the exact model IDs configured in your environment.

### Delegation Rules
1. **Plan first, then delegate:** The parent thread (`Gemini Neon`) acts as the Orchestrator/Planner. Do not perform multi-file edits or routine implementation directly in the orchestrator thread when `delegate_task` is available.
2. **Use `delegate_task` for execution:** Delegate file edits, boilerplate implementation, refactoring, and test runs to subagents running `Gemini Hydrogen` (or `Gemini Helium` for lightweight research/lookup tasks).
3. **Keep delegation briefs self-contained:** Every `delegate_task` prompt must include:
   - **Goal:** Concrete objective for the subtask.
   - **Target files:** Exact files or directories in scope (and any files not to touch).
   - **Constraints:** Conventions, security/validation rules, and boundaries.
   - **Acceptance criteria:** Exact checks/commands that must pass before returning.
   - **Return format:** Summary of changed files, command outputs, and any blockers.
4. **Escalation & recovery:** If a delegated executor fails twice on the same issue or hits a design ambiguity, stop retrying—return control to the Orchestrator (`Gemini Neon`) to audit the failure, revise the plan, and re-delegate with clearer instructions.
5. **Final review:** Before completing the task, the Orchestrator reviews all diffs against the plan and confirms verification checks pass.

## Project Verification

Run from the repository root (`CGO_ENABLED=1` required for SQLite):

```sh
go test ./...
go vet ./...
go build -o bin/siteinspect ./cmd/server
```

- Do not commit `data/siteinspect.db`, `.env`, or uploaded inspection artifacts.
- Preserve existing security middleware guarantees (bound SQL parameters, CSRF checks, Host/Origin validation, and template escaping).
