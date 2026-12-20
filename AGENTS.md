For every project request, follow `.codex/workflow.md`. This applies to questions, code walkthroughs, bugs, features, refactoring, and follow-up messages. Use the current conversation to remember which change we are discussing and whether I have approved it.

## Project skills

Select the relevant skills automatically, even when the user does not name them.

- For business requirements, workflows, feature scope, user stories, or acceptance criteria, read and follow `.agents/skills/senior-business-analyst/SKILL.md`.
- For architecture, API or database design, scalability, or technical trade-offs, read and follow `.agents/skills/senior-system-design-engineer/SKILL.md`.
- When both apply, use the business requirements to guide the technical design. Reuse decisions already made in the conversation.

Keep the question, approval, and verification rules in `.codex/workflow.md` in effect when using either skill.

## Continuous Execution

After the user approves the implementation plan, continue executing
all approved milestones until the complete request is satisfied.

For each milestone

1. Read the current plan and progress file.
2. Implement the next incomplete milestone.
3. Run relevant build and tests.
4. Fix failures caused by the implementation.
5. Verify acceptance criteria.
6. Update the progress file with results.
7. Immediately continue to the next milestone.

Do not end the task after completing a single milestone when
approved work remains.

Do not ask the user to say "continue" between milestones.

Preserve the existing architecture and avoid unrelated refactoring.

Stop only when

- All approved requirements are implemented and verified.
- A genuine blocker requires user input or authorization.
- The user explicitly asks to stop.
- A platform or usage limit prevents further execution.

If blocked, record completed work, remaining work and the exact blocker.

Before finishing, review the entire plan against the actual code
and report any incomplete or unverified requirements.
