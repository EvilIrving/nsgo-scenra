# Editor

An editor is one folder's tab: the document shown, its history, its conversations and the views drawing them. The user and the agent share it only through the folder's files, so the editor's job is to show those files faithfully, let the user point at parts of them, and tell the agent what it cannot see.

## Tabs and documents

- Each tab is an editor made in a scope of its own, owned by the tabs rather than the view that opened it, so a folder keeps its document, history and conversations while another shows or its Home card leaves, and only closing the tab ends them.
- A folder opens in one tab, on the file it showed last, which opening it again shows. Other files than Scenra files open nothing, rather than the folder holding them. Hidden tabs stay laid out, as canvases and charts must, and only hide.
- The tabs name the folders, so Scenra leaves out the editor's `Header`.
- An editor has one document open, so leaving it, for another file, by closing the tab or the window, saves it instead of asking. Undo history goes with it.
- A file an agent leaves unparsable keeps the last version that parsed, and the server tells the agent why.
- A file that never parsed shows its error with an offer to ask the agent to fix it, and is never saved over.
- A file moved or deleted while it shows closes, or, with unsaved changes, stays until the user saves it back or leaves it, which drops them, as writing it back unasked would undo an agent's move.
- A recent folder's cover is a design drawn small by `Cover`, so the Home tab tells projects apart without images of its own.
- Recent folders not there stay, faded, until the user removes them, as a drive unmounted holds them; restoring tabs at start leaves their order alone.

## Canvas

- A design lays out at its device's size or the size its line sets, so agents can change it; a flow lays out at the size its diagram takes.
- The panes compose NSGo's `camera.View` with their content, since NSGo's zooming scroll views exist only on Apple platforms and its flow diagram has no camera.
- A file's designs or flows pack in rows, in order and the file's gap apart, where the whole fits a landscape pane at the largest scale.
- The cameras run under the floating toolbar and composer, so panning works there. Designs and components fit clear of them by hand, as NSGo's camera fits within one margin on every edge; the flow chart keeps the camera's own fit, which follows its diagrams as they lay out.
- The camera hands the pointer on in content points and the panes find the element from the elements' frames, so what a press means is decided in one place, into uses and outlets too. Only turning a [3D model](models.md#drawing) takes the pointer in the content itself.
- Elements are named by their paths, which the selection and the server use. A use's elements are hit-tested by keys joining the use's path and theirs, so their taps play while they select the use.
- The flow pane keeps a diagram per flow index, following the document instead of remounting per file, and the design covers it while a design shows.
- The chart fits only once a change's batch is over: remounting it, or fitting it while it takes new data, trips NSGo's commit check on macOS.

## Playing and annotating

- A design plays as the app would: a tap opens another design, moving the camera there, and a close returns along the editor's trail of opened designs.
- Taps are the press of the design, so pressing selects only elements without a tap; elements with a tap are selected by secondary click or Alt-press.
- The tab shown is the pane's state, not the file's, and resets when another file shows. What can be tapped flashes when a design shows or is read again.
- A note is an attribute of its element, so it stays with the design through edits where paths shift and shows as a read-only property in the inspector.
- The components page draws each component as its file does, beside its variants, packed per group to waste the least of a landscape pane. Small ones scale up to stay legible.
- The document stays open beneath the components page, as the flow pane must, and choosing any file leaves the page.

## Agents and the server

- The assistant draws its conversations with NSGo's `ui/chat`, not Agio's `chatview`, so its composer stays one view across conversations and can float alone over the canvas.
- The conversation and the composer's choices show only while the assistant has the focus, keeping the canvas clear; at rest the composer is one line beside Send, over which a run that ended unseen leaves its reply's first line or its error.
- The conversation stays laid out while hidden, so the card opens by growing, not by building the transcript. Desktop platforms leave the focus in a field the user clicks away from, so a press on the workspace, header or sidebar takes it.
- A folder's conversations work in it with Agio's full access, as a design and its flows are made together.
- Agio persists nothing, so the editor keeps by folder what resumes conversations whose agents started a session, with the sessions of the agents each switched from, so a switch keeps one conversation.
- Leaving the folder or closing its tab stops their agents, so Scenra asks first while one works, as closing the window or quitting does, since a turn cut short cannot be undone once its tab is gone.
- Editors under the same storage prefix read the kept conversations again before writing them, since each tab keeps only its own folder's.
- One MCP server serves every tab's agents. The conversation starts with a short prompt that names its tab and asks for design instructions with its first view, so the launch argument fits on one line. The folder gives the tab a stable ID across resumes.
- Agents cannot see the canvas, and NSGo neither lays out nor captures views outside a window. The workspace keeps an unseen layer laying out the folder as the canvas would, and the server reports from those frames.
- Rendered PNGs come from a panel beside the displays rather than a hidden window, whose captures lose glass and blurs.
- `Check` tells hosts without an editor the server's problems of a folder or file, and so never how designs lay out.
- Classes NSGo does not know reach the agent through the server, since a design is a draft of a few primitives shaped by Tailwind CSS classes rather than ready-made controls.

## Git and icons

- The sidebar shows each file's changed lines by running the user's Git, so Scenra reads no repository itself.
- The scan runs Git every few seconds, since commits change its answer without changing files, and never takes locks the user's Git commands need.
- `flowfile` names icons by their Lucide names, or older ones it maps to them, as it cannot import NSGo. Run `go generate` after updating NSGo to regenerate the lists.
