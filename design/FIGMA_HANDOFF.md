# DeployFlow Figma handoff

Target new file: https://www.figma.com/design/14FTfddV71yA23nZXzhtRI/Untitled

Use this handoff as the design reference for that Figma file. Preserve the product flow and improve the visual composition. `figma-state.json` contains identifiers from an earlier session; do not assume its file or node IDs exist in the new file.

## Product and visual direction

Design a confident, clear operations dashboard for a person deploying applications to their own Linux servers. The primary question on each screen is what is live, what is changing, and what action is safe to take next. Use ink navigation, a pale canvas, white cards, blue actions, and explicit green, amber, and red status colors. Use DM Sans for interface text and IBM Plex Mono for commands, hashes, and logs. Avoid decorative density around deployment progress and recovery actions.

## Screen groups

| Group | Design coverage |
| --- | --- |
| Foundations | Color, spacing, typography, button variants, input and status components. |
| Layout | Desktop shell, navigation, cards, banners, tables, steps, and prototype links. |
| Account | Account entry and recovery. |
| Main | Overview, project setup, GitHub connection, server enrollment, pipeline review, environment, deployment progress and outcomes, and servers. |
| Operations | Databases, files, credentials, members, and settings. |
| States | Confirmations, offline agent, trash, backup and restore progress, access denied, empty workspace, loading, feedback, and mobile examples. |

## Design requirements

1. Build reusable components and clear variants for default, hover, focus, disabled, and loading controls; status badges; form fields with help and validation; banners and toast alerts; dialogs; skeleton rows; and progress steps. Keep status text visible alongside color.
2. Make the setup journey usable end to end: empty workspace → create project → connect GitHub → enroll server → configure pipeline → review setup pull request → view environment. Show waiting, validation, and retry states at the steps that need them.
3. Make deployment results unmistakable. During deployment, show the current live release, candidate release, completed and pending stages, and progress without implying traffic has switched early. On failure, show the failed check, confirm the previous release is still serving, and provide logs and a retry path. On success, show the live commit and image digest.
4. Cover operational feedback for agent offline; low disk; credential sync and expiry; backup upload; restore test; invitation sent; settings saved; access denied; file trash; and destructive confirmations. Toast alerts should supplement persistent status on long-running or consequential operations.
5. Add realistic empty, no-results, and error treatments for tables and searches. Preserve entered values after recoverable form errors. Show when actions are unavailable and why.
6. Use a 1440 px desktop frame and a narrow mobile frame. On mobile, prioritize current status and the next action; replace wide tables with cards or horizontal scrolling where comparison is essential. Ensure dialogs fit the viewport.
7. Provide light and dark variants for key screens and components. Check contrast, visible focus, 44 px touch targets, logical reading order, and reduced-motion behavior. Annotate live-region behavior for progress and actionable errors.
8. Link prototype actions for the main setup and deployment paths, plus cancel, retry, rollback confirmation, file restore, and access recovery. Mark illustrative preview links as examples rather than production behavior.

## Quality check before handoff

Inspect the actual Figma frames for overflow, clipping, misaligned content, illegible small text, inconsistent spacing, broken component instances, and missing prototype destinations. Review at least the overview, setup, deployment running, deployment failed, files, database restore, loading, and mobile screens in both relevant themes. A rendered Figma review is required to confirm the design.
