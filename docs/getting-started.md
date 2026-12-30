# Getting started

This tutorial takes you from a fresh install to a small sign-in screen in a project of your own. You draw part of it by hand, turn a button into a reusable component, ask an agent to finish the screen, and export the result.

Shortcuts are written for macOS. On Windows and Linux, use Ctrl for ⌘ and Alt for ⌥.

## Before you start

- [Install Blueline](install.md).
- Pick a folder to use as the project. The folder of an app you are working on is a good choice. An empty folder works too.
- Optional: [set up an agent](agent.md#set-up-an-agent). You need one only for step 5.

## 1. Add a project

A project is a folder that Blueline tracks. Its designs are files in a `.blueline` folder inside it.

1. Open Blueline. It shows **Home**.
2. Choose **Add project** and select your folder.

The project opens in the sidebar. Right-click it there and choose **New design**: Blueline creates the `.blueline` folder and opens a design called **Untitled**. If the folder already holds designs, they are listed under the project.

You now see the editor:

- The sidebar on the left edge has **Home**, your project with its designs, and **Settings**.
- The panel beside it has the **Agent**, **Layers**, **Assets** and **Comments** tabs.
- The canvas is in the middle, with the tool strip on its left edge.
- The inspector on the right shows the properties of whatever is selected.

Double-click **Untitled** in the sidebar and rename it to `Sign in`. This renames the file to `.blueline/Sign in.ble`.

## 2. Draw a screen

A frame is a container for other layers. A top-level frame is one screen of your app.

1. Press F for the **Frame** tool and drag on the canvas to draw a tall rectangle. This is the screen.
2. Press R for the **Rectangle** tool and drag a short, wide rectangle over the lower part of the frame. This is the button.
3. Press T for the **Text** tool and click on the button. A text layer appears.
4. Double-click the text, change it to `Sign in`, and click an empty part of the canvas to finish.

Open the **Layers** tab. It lists the frame, the rectangle and the text. Select one and the inspector's **Properties** tab shows its size, fill and other properties.

Blueline saves as you work. A dot beside the design in the sidebar means changes are not yet written.

## 3. Make the button a component

A component is a reusable layer. Each place you use it is an instance, and instances stay linked to the source.

1. Click the rectangle, then Shift-click the text, so both are selected.
2. Press ⌘⌥K, or choose **Create component** from **…** at the top of the inspector. Blueline groups the two layers into one component.
3. Open the **Assets** tab. The button is listed under **Components**, in **This design**.
4. Click it to insert an instance, and drag the instance to another spot on the canvas.

Now change the source. In **Layers**, select the rectangle inside the original button and pick a different fill in the inspector. The instance changes too.

In **Layers**, drag the button and its instance onto the frame. They now belong to the screen, and move, export and present with it.

## 4. Undo and look back

Press ⌘Z to undo and ⌘⇧Z to redo. Every change is an undo step, including the changes an agent makes.

Blueline also keeps earlier versions of each design. The clock button in the header opens them. See [Version history](editing.md#version-history).

## 5. Ask an agent to finish the screen

This step needs an agent. Skip to step 6 if you have none.

1. Open the **Agent** tab in the left panel.
2. Choose the model button under the message, then pick your agent at the top of the menu. If none is listed, see [Set up an agent](agent.md#set-up-an-agent).
3. Type a request and press Enter:

   ```text
   Finish this sign-in screen. Add a title, email and password fields above the button, and a "Forgot password?" link.
   ```

The panel shows what the agent says and names its latest action. The layers it reads and changes are outlined on the canvas while it works.

When it finishes, look at the screen. Everything the agent did to a design in one request is a single undo step, so one ⌘Z takes it all back. **Stop** ends a request early and keeps the changes made so far.

Your request and any attached files go to the model service of the agent you chose. The agent can use Blueline's design tools without asking. Anything else it tries, such as writing a file or running a command, needs your approval or is refused. See [Permissions and safety](agent.md#permissions-and-safety).

## 6. Export and present

1. Select the frame.
2. In the inspector, choose **+** beside **Export**, keep **PNG** and **2x**, and choose **Export…**.
3. Choose where to save the file.

Open the PNG to see your screen as an image.

To present the design, choose **Present** at the bottom of the inspector, or press F5. Each top-level frame is a slide. The arrow keys move between slides and Esc leaves. To click from screen to screen, [link layers to frames](export.md#link-screens-together).

See [Export and present](export.md) for PDF, SVG, HTML and React output.

## 7. Find your files

Open your project folder in a file manager or terminal. The `.blueline` folder holds `Sign in.ble`. Designs are JSON files, so you can commit `.blueline` to version control with the rest of the project.

Edit `.ble` files with Blueline, not by hand. An open design can be ahead of its file.

## Next steps

- [Editing designs](editing.md): the canvas, auto-layout, slots and comments.
- [Design systems](design-systems.md): keep colours, type and components in one place, with light and dark modes.
- [The Agent panel](agent.md): attachments, skills, standing instructions and conversations.
- [Bring in a web page](browser.md): import a page of your running app as layers.
- [Command line](cli.md): render, export and run agents from scripts, and connect Claude Code, Cursor and other MCP clients.
- [Keyboard shortcuts](shortcuts.md).
