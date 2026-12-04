# Brand

Open [preview.html](preview.html) for the logo, mark and colour scheme side by side.

| File | Use |
|---|---|
| `machiot-logo.svg` | Yellow icon and white wordmark, transparent, for navy backgrounds |
| `machiot-logo-on-navy.svg` | The same on its own navy tile |
| `machiot-logo-light.svg` | All navy, for white or light backgrounds |
| `machiot-mark.svg` | Icon on a navy tile: app icon and favicon (`web/public/favicon.svg`) |

| Colour | Hex | Use |
|---|---|---|
| Navy | `#0B1B3A` | Sidebar, brand surfaces |
| Navy 800 | `#132A55` | Raised surfaces and hover on navy |
| Signal yellow | `#FFC423` | Icon, accent, primary action (10.7:1 on navy) |
| White | `#FFFFFF` | Wordmark and text on navy (17:1) |
| Mist | `#A8B3CC` | Secondary text on navy (8.1:1) |
| Deep gold | `#8A6100` | The accent as text on white (5.5:1) |

Yellow on white is 1.6:1, so on light backgrounds use the all-navy logo. The tokens live in `web/src/index.css` (`--color-navy`, `--color-signal`, …) and the React logo in `web/src/components/logo.tsx`.

The wordmark is set in [Enigmatic](https://www.fontsquirrel.com/fonts/Enigmatic) Bold by Darren Rigby (freeware), converted to outlines, so no font file ships.
