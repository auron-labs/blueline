# Install Blueline

Blueline runs on macOS, Windows and Linux. Each release holds the desktop app and `blueline-cli`, which runs the same features without a window.

## Download

Download the file for your system from the [latest release](https://github.com/auron-labs/blueline/releases/latest).

| System | File |
| --- | --- |
| macOS | The `.dmg` disk image. |
| Windows | The `blueline-setup-<version>-<arch>.exe` installer. |
| Linux | The `.deb` package, the `.rpm` package, or the `.tar.gz` archive with `install.sh`. |

Choose the file that matches your processor when a release offers more than one. `amd64` and `x86_64` mean Intel and AMD processors. `arm64` and `aarch64` mean ARM processors, including Apple silicon.

Releases are not signed yet, so macOS and Windows ask you to confirm the first time you open the app.

## macOS

Blueline needs macOS 12 or later.

1. Open the `.dmg`.
2. Drag **Blueline** into your Applications folder.
3. Open Blueline from Applications. macOS says it cannot verify the app.
4. Open **System Settings → Privacy & Security**, scroll to **Security**, and choose **Open Anyway** next to Blueline.

## Windows

1. Run the installer.
2. If Microsoft Defender SmartScreen shows "Windows protected your PC", choose **More info**, then **Run anyway**.

The installer needs no administrator rights. It installs Blueline for your user account in `%LOCALAPPDATA%\Programs\Blueline` and adds a Start menu shortcut.

## Linux

Blueline needs GTK 3 and WebKitGTK. The packages install them for you. In the commands below, use the name of the file you downloaded.

On Debian and Ubuntu:

```sh
sudo apt install ./blueline_<version>_amd64.deb
```

On Fedora and other RPM systems:

```sh
sudo dnf install ./blueline-<version>-1.x86_64.rpm
```

On any other distribution, or to install without root, download the archive and `install.sh` into the same folder and run:

```sh
sh install.sh blueline-<version>-linux-amd64.tar.gz
```

This installs the app in `~/.local/blueline.app` and adds it to your application menu. If WebKitGTK is missing, the script says so and prints the command that installs it.

## Check that it works

Open Blueline. It shows **Home**, with a **Projects** heading and an **Add project** button. Continue with [Getting started](getting-started.md).

## Install the command line tool

`blueline-cli` is inside the app. To run it from a terminal on macOS or Linux:

1. In Blueline, open **Settings** (**Window → Settings…**).
2. In the **Command line tool** row, choose **Install**.
3. Make sure `~/.local/bin` is on your shell's `PATH`.

Check it from a new terminal:

```sh
blueline-cli version
```

It prints the version and build revision, such as `blueline-cli 0.1.0 (2c851ffbb8ff)`.

The installed command is a link to the copy inside the app, so it updates with the app. On Windows, `blueline-cli.exe` is in the folder Blueline is installed in. Run it from there, or add that folder to your `PATH`.

See [Command line](cli.md) for what it does.

## Set up an agent

The Agent panel uses an agent command-line tool that is already installed and signed in on your machine, such as Gemini CLI, OpenCode or Codex. Blueline installs none itself. See [Set up an agent](agent.md#set-up-an-agent).

## Update

Blueline does not update itself. Download the newer release and install it the same way. It replaces the installed version and keeps your projects and settings.

If you installed `blueline-cli` from Settings, it follows the app. When a different copy is installed at `~/.local/bin/blueline-cli`, Home shows "The installed blueline-cli is out of date." with an **Update** action.

## Uninstall

| System | How |
| --- | --- |
| macOS | Move **Blueline** from Applications to the Bin. |
| Windows | Remove **Blueline** in **Settings → Apps**. |
| Linux, package | Remove the `blueline` package with your package manager. |
| Linux, `install.sh` | Run `sh install.sh --uninstall`. |

If you installed the command line tool, also delete `~/.local/bin/blueline-cli`.

Uninstalling leaves your projects and Blueline's own files in place. See the next section to remove those too.

## Where Blueline keeps its files

Your designs stay in your project folders. Blueline has no accounts and no hosted service.

| What | Where |
| --- | --- |
| Designs, design systems, images, project libraries, to dos and implementation links | `<project>/.blueline/` |
| The project list, preferences, Agent conversations, version history, your component libraries, and the last twelve directions `deal_direction` dealt (ground and hue only) | Blueline's folder in your system's configuration directory |
| Logs of the app and the background process | Blueline's folder in your system's log location: `~/Library/Logs/blueline` on macOS, `%LocalAppData%\blueline\Logs` on Windows, `$XDG_STATE_HOME/blueline` (default `~/.local/state/blueline`) on Linux. The app writes `blueline.log` and the background process `daemon.log`; a crash's trace goes to `blueline-crash.log` or `daemon-crash.log`. |

Blueline's configuration folder is:

| System | Folder |
| --- | --- |
| macOS | `~/Library/Application Support/blueline` |
| Windows | `%AppData%\blueline` |
| Linux | `$XDG_CONFIG_HOME/blueline`, or `~/.config/blueline` |

Two things leave your machine:

- When you use the Agent panel, your request and attached files go to the model service of the agent you chose. See [what is sent](agent.md#what-is-sent-to-the-model-service).
- A build made with a `SENTRY_DSN` reports unexpected errors and crashes to its maintainers' Sentry project. Reports carry error text and stack traces, with paths under your home folder shortened to `~`. Design files are not attached. A build made without one sends nothing unless `SENTRY_DSN` is set when it runs. See [Error reporting](development.md#error-reporting).
