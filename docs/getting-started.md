# Getting started

This guide takes you from nothing to an ESP32 board you control from your browser. You don't need to program, use a terminal or install anything besides Machiot. It takes about 15 minutes, plus a one-time download while Machiot sets itself up.

You will:

1. [Install Machiot](#1-install-machiot) on your computer
2. [Create your account](#2-create-your-account)
3. [Flash a board over USB](#3-flash-a-board-over-usb) and connect it to your Wi-Fi
4. [Turn on an LED](#4-turn-on-an-led) from the dashboard
5. [Make the board act on its own](#5-make-the-board-act-on-its-own) with a loop

## What you need

- **A computer** running Windows 10 or 11, macOS, or Linux, with **Chrome or Edge**. Firefox and Safari can't talk to USB devices, so they can't flash a board.
- **A board.** An **ESP32 DevKitC** (any ESP32 board with a WROOM-32 module works) or an **ESP8266 NodeMCU v3**. They cost a few dollars online.
- **A USB data cable.** Many cheap cables only carry power. If your computer doesn't notice the board when you plug it in, try another cable first.
- **A 2.4 GHz Wi-Fi network** with its name and password. ESP boards can't join 5 GHz networks. Most home routers offer both; if yours shows two names, use the one without "5G".

The computer and the board must be on the same network, and the computer has to stay on while you use the board.

## 1. Install Machiot

Download the installer for your computer from the [latest release](https://github.com/machiot/machiot/releases/latest). Look under **Assets**:

| Your computer | Download | Then |
|---|---|---|
| Windows | `machiot-<version>-windows-setup.exe` | Run it and click through the setup |
| macOS | `machiot-<version>-macos.pkg` | Open it and click through the installer |
| Ubuntu, Debian | `machiot_<version>_amd64.deb` | Double-click it, or run `sudo apt install ./machiot_*.deb` |
| Fedora, RHEL | `machiot_<version>_amd64.rpm` | Run `sudo dnf install ./machiot_*.rpm` |

> **"Windows protected your PC"** or **"cannot be opened because it is from an unidentified developer"**: the installers aren't code signed yet. On Windows click **More info → Run anyway**. On macOS right-click the package and choose **Open**, or allow it in **System Settings → Privacy & Security**.

### On Windows, step by step

1. Double-click the setup file you downloaded. When Windows asks whether to let it make changes, click **Yes**: it installs into Program Files and lets your boards through the firewall.
2. Choose **I accept the agreement** and click **Next**. Machiot is free software under the AGPL licence.

   ![Setup: the licence agreement, with I accept the agreement chosen](img/install-windows-license.png)

3. Keep the suggested folder and click **Next**.
4. Tick **Create a desktop shortcut** if you want one, click **Next**, then **Install**.

   ![Setup: the optional desktop shortcut](img/install-windows-tasks.png)

5. Leave **Start Machiot now** ticked and click **Finish**.

   ![Setup: the last page, with Start Machiot now ticked](img/install-windows-finish.png)

### Start Machiot

If it isn't running yet, start **Machiot**: from the Start menu on Windows, from Applications on macOS, or from the applications menu on Linux.

A small terminal window opens. **Leave it open**: it is Machiot running, and closing it stops Machiot. Your browser opens by itself at <http://localhost:8444>.

If your computer asks whether to let Machiot through the firewall, choose **Allow**, on private networks at least. Your board needs that to reach Machiot.

The first start downloads Machiot's database and starts installing its firmware builder, with progress bars in the browser. That takes a minute or two, once.

![Machiot is starting: progress bars for the database download and the firmware builder](img/first-start.png)

## 2. Create your account

When the download is done, the browser asks you to create the first account. It is the owner account, which can do everything. Use a password of 12 characters or more.

![Create your account: email, password and the password again](img/create-account.png)

You're in. The dashboard is empty until you add a board.

While you read on, Machiot installs its firmware builder in the background, about 1 GB. You'll see progress bars in the dashboard. It's needed the first time you flash a board, so the first flash may wait for it to finish.

## 3. Flash a board over USB

Flashing puts Machiot's firmware on the board and tells it your Wi-Fi details. It erases whatever was on the board before.

1. Plug the board into your computer with the USB cable.
2. In the dashboard, open **Devices** and click **Add device**.
3. Under **Board**, pick your board: **ESP32 DevKitC (WROOM-32)** or **NodeMCU v3 (ESP8266 ESP-12E)**. Give it a name if you like, say `desk-lamp`.
4. In **Or flash over USB**, enter your **Wi-Fi name** and **Wi-Fi password**. Leave the password empty for an open network.
5. Click **Flash and add**.
6. The browser lists serial ports. Pick your board, which usually shows up as **CP2102 USB to UART Bridge**, **CP210x** or **USB-SERIAL CH340**, and click **Connect**.

![Add device: pick the board, then enter the Wi-Fi details and click Flash and add](img/add-device.png)

Progress bars show each step: getting the firmware, erasing and writing the board, then sending the Wi-Fi and server settings. The first time, getting the firmware can take several minutes, because Machiot builds it on your computer. Later boards take about a minute.

When it's done, the board restarts, joins your Wi-Fi and the dashboard opens its page. It shows as **online**, and you can unplug it from the computer and power it from any USB charger.

![Devices: the board you added, online](img/devices.png)

### If the flash doesn't work

| What you see | What to do |
|---|---|
| The port list is empty, or your board isn't in it | Try another USB cable (it may be power-only) and another USB port. If it still isn't there, install the USB driver for the board's chip: [CP210x](https://www.silabs.com/developers/usb-to-uart-bridge-vcp-drivers) or [CH340](https://www.wch-ic.com/downloads/CH341SER_EXE.html) (the chip's name is printed on the small chip next to the USB socket), then unplug and replug the board. |
| "To flash over USB, open this page in Chrome or Edge on a computer" | You're in Firefox, Safari or on a phone. Open <http://localhost:8444> in Chrome or Edge. |
| The port is busy, or it fails right after you pick it | Another program has the board open. Close the Arduino IDE, PlatformIO or any serial monitor and try again. |
| It hangs at "Connecting to the board…" | Hold the board's **BOOT** button (on a NodeMCU it's **FLASH**), click **Flash and add** again, and let go when the progress bar moves. |
| "This board is an ESP8266, not an ESP32" (or the other way round) | You picked the wrong board in step 3. Pick the one that matches. |
| "The board stopped answering" | Unplug the board, plug it back in and click **Flash and add** again. |
| The board flashed but never comes online | Check the Wi-Fi name and password, and that it's a 2.4 GHz network. Then check that the firewall allows Machiot (see step 1) and flash again. |

**Wrong Wi-Fi, or moved the board to another network?** Press the board's **EN** (or **RST**) button, then within one second hold **BOOT** for three seconds. The board forgets its settings, and you can flash it again from **Add device**.

**Keep your computer's address.** The board remembers your computer by its address on your network. If your router hands the computer a new address, boards set up earlier can't find it any more. In your router's settings, look for a *DHCP reservation* (or *static lease*) and give your computer a fixed address.

## 4. Turn on an LED

Most ESP32 boards have a small LED on **GPIO2**, which you can switch from the dashboard.

1. On the board's page, open the **Pins** tab. The picture on the left is your board, pin by pin.
2. Find the **GPIO2** card. Under **Set mode…**, choose **output**.
3. Click **Turn on**. The LED on the board lights up. Click **Turn off** to switch it off again.

![Pins: every pin's live state, next to the board's pinout](img/pins.png)

Pins set as inputs show their live value. To try one, set **GPIO4** to **input** and connect it with a jumper wire to **GND** and then to **3V3**, clicking **Read** each time: the card shows **low** and then **high**.

> Pins marked **boot strap** affect how the board starts. Leave them alone until you know you need them.

## 5. Make the board act on its own

So far the dashboard does the work. A **loop** is a small program the board runs by itself, even when your computer is off. You draw it instead of writing code.

1. Open the **Loop** tab.
2. From the list on the left, add a **Digital input** and a **Digital output**.
3. Click each one and pick its pin on the right, say GPIO 34 for a button and GPIO 25 for an LED.
4. Drag from the input's right dot to the output's left dot to wire them together.
5. Click **Validate**, then **Deploy**.

![Loop: a digital input wired to a digital output](img/loop.png)

Deploy builds new firmware with your loop in it and sends it to the board over Wi-Fi, so the board can stay unplugged from the computer. The LED now follows the button, and the board does this by itself.

## What next

- **More boards:** repeat step 3 for each one. They all show up in **Devices**.
- **Displays and sensors:** the **I2C** tab drives SSD1306 and HD44780 displays, the ADS1115 analog input, the DS3231 clock and the AT24C32 memory. See [I²C](i2c.md) for wiring.
- **Health:** the **Health** tab shows the board's CPU, memory and Wi-Fi signal.
- **Other people:** add them in **Users**, with a role that limits what they can change.
- **A real server:** when Machiot outgrows your computer, run it on a server with Docker. See [Deployment](server/deployment.md).

## Good to know

- **Your data** stays on your computer, in `%AppData%\machiot` on Windows, `~/Library/Application Support/machiot` on macOS and `~/.config/machiot` on Linux. Uninstalling Machiot keeps it.
- **Stopping Machiot** stops the dashboard, but boards keep running their loops. They reconnect when Machiot starts again.
- **Security:** boards talk to Machiot over an encrypted connection, with a certificate Machiot made for itself. That's why boards for this computer are set up over USB: the setup Wi-Fi on the board can't hand over that certificate.

More detail on the installers and on desktop mode is in [Installers](server/installers.md).
