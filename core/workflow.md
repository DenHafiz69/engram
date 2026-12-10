# Workflow

- Favor simple, fast, local-first tools with minimal dependencies (Go, SQLite, standard library).
- Start new tasks on a dedicated git branch; commit completed work without pushing unless asked.
- Verify changes with automated tests before reporting done.
- Keep tool outputs, memory entries, and context low-token and high-density.
- Never silently swallow errors or weaken checks to make tests pass.
