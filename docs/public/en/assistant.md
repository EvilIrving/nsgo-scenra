---
title: Design with the assistant
description: Talk to the assistant, review and undo its turns, and play and inspect the designs it draws.
group: Use Scenra
order: 30
---

Each folder tab has three parts: the sidebar lists the folder's files, the canvas shows the file you picked, and the assistant's composer floats at the bottom. The files are the only thing you and the agent share, so what it writes is what you see.

## Talk to the assistant

Press ⌘L or click the composer, describe what you want and send it. The conversation opens above the composer while it has the focus and folds back to one line when you return to the canvas.

- The agent knows which file is open and what you selected, so you can point at an element and ask about it.
- It works in the open folder, so it can read the project's code and chart how it really works.
- It reads the notes on your designs and keeps them true as it changes the screens.
- Stop it with **Stop Agent** (⌘.), and search the transcript with **Find in Conversation** (⌘F).

## Review and undo

- Sending a message saves your changes first. You cannot edit while the agent works.
- Each turn of the assistant undoes as one step, however many files it touched.
- If the agent leaves a file it cannot read, the canvas keeps the last version that read and the agent is told why. A file that never read shows its error and **Ask the Assistant to Fix It**.
- In a Git repository, the sidebar shows the lines each file changed since the last commit.

## Agents, models and conversations

- Choose the agent, model and reasoning level in the composer. New conversations keep the choices made last.
- **Settings** lists the agents Scenra found and turns them or their models on and off; see [Settings and privacy](settings.md).
- A folder keeps its conversations, and opening it again resumes them.
- Closing a tab or the window stops its agents, so Scenra asks first while one is working.

## Inspect and play designs

- Select an element to see its properties and notes, which record what the design cannot show, such as when something changes.
- Designs play as the app would: pressing an element with a tap opens another design, closes the one shown or switches tabs. Select such an element with a secondary click or Alt-press.
- A design can fill an outlet of another, such as a window's content area, so the window stays while its screens change.
- Drag a 3D model to turn it.

## Canvas and views

| Command | Shortcut |
| --- | --- |
| Actual Size | ⌘1 |
| Fit to Window | ⌘2 |
| Zoom In / Zoom Out | ⌘= / ⌘- |
| Hide Side Panels | ⌘B |
| Components | ⌘⇧K |
| Wireframe Mode | ⌘Y |
| Export PNG… (the selected element, or the file shown) | ⌘⇧E |
| Reopen Closed Tab | ⌘⇧T |

The **View** menu also shows the folder's **Variables**, hides component outlines and lays a flow chart out **Left to Right**. The canvas toolbar picks the language and theme the designs show in. On Windows and Linux, ⌘ is Ctrl.
