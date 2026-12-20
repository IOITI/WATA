# WATA's logo

The logo kit, as it was delivered on 20 December 2026, is [`wata-kit/`](wata-kit/), with its own notes in French
([`wata-kit/LISEZMOI.md`](wata-kit/LISEZMOI.md)). Nothing in it is edited: a newer kit replaces the folder whole.

## What is where

| Folder | Files | For |
|---|---|---|
| `logo/` | `wata-logo.svg`, `wata-logo.png` (2400×1600), `wata-logo-1200.png` (1200×800) | The logo, on a transparent ground. Its cream outline, a sticker's, reads on a dark ground as on a light one. The SVG's letters are outlines: it needs no font. |
| `icone/` | `wata-icone.svg`, `wata-icone-1024.png`, `wata-icone-512.png`, `wata-icone-192.png` | The application's icon: a tile with rounded corners, transparent around it. |
| | `favicon.ico` (16, 32 and 48 px), `favicon.svg` | A browser's tab: the pastille alone, its "w" larger, so that it reads at 16 px on a light tab as on a dark one. |
| | `apple-touch-icon.png` (180 px), `wata-icone-maskable-512.png` | A phone's home screen, full bleed: the system rounds the corners. The maskable one keeps everything inside Android's safe zone. |
| | `wata-icone-app-store-1024.png`, `wata-icone-google-play-512.png` | Store listings, should an app ever be published: opaque squares, whose corners the stores round. |
| `animation/` | `wata-animation-carre.mp4` (1080×1080) and `.gif` (720×720), `wata-animation-16x9.mp4` (1920×1080) and `.gif` (960×540) | Three seconds each: the animation (2 s), then the logo, on night blue. |
| `web/` | `wata-logo.js`, `wata-logo-demo.html` | The logo as a web component, `<wata-logo>`, which plays on hover; its demo page, to open in a browser. |

## Colours and type

- Night blue `#000B24`: the outlines, the relief, the star, the grounds.
- Pink `#FFB3D4`: the letters, the icon's ground.
- Yellow `#FFB317`: the chart.
- Cream `#EFEEE9`: the inside of the orbit, the sticker's outline.
- Blue `#0A63E8`: an accent.
- The face is Anybody, Expanded Black Italic (width 150, weight 900), under the SIL Open Font License. Every file of
  the kit has its letters as outlines, so nothing loads the font.

These are the logo's colours, not the console's: the admin's design stays ioiti-ui's, and its accent each operator's
choice.

## Where the console uses it

`admin_ui` keeps copies of seven of the kit's files, byte for byte. `src/brand/brand.test.ts` holds them equal to the
kit's.

| In `admin_ui` | From the kit | Shown |
|---|---|---|
| `public/favicon.ico`, `public/favicon.svg` | `icone/` | The browser's tab (`index.html`). |
| `public/apple-touch-icon.png` | `icone/` | An iPhone's home screen. |
| `public/wata-icone-192.png`, `wata-icone-512.png`, `wata-icone-maskable-512.png` | `icone/` | The web manifest (`public/manifest.webmanifest`): the admin added to a home screen opens on night blue. |
| `src/brand/wata-logo.js` | `web/` | The logo at the top of the sidebar (`components/WataBrand.tsx`) and on the sign-in page, through `components/WataLogo.tsx`. Never edited: `wata-logo.d.ts` beside it gives its types. |

- **The sidebar.** The logo is a link to the dashboard, with "Admin" and the version beside it. It plays on hover and
  when the keyboard focuses its link. Folded to its icons, the sidebar shows the favicon's pastille instead.
- **The sign-in page.** The logo plays its whole animation once, above the heading.
- **Motion.** The logo stays still when the system asks for reduced motion.
- **No tooltip.** The logo takes no pointer: the box around it plays it, so the title of its SVG never shows as a
  tooltip.
- **Tests.** Tests put a stand-in in its place (`src/test/fakeWataLogo.ts`): jsdom would apply the stylesheet of its
  shadow root to the whole page.

The root README's header is `logo/wata-logo-1200.png`.

## A newer kit

1. Replace `docs/brand/wata-kit/` with the new kit's folder, whole.
2. Copy the seven files above over their copies in `admin_ui`.
3. In `admin_ui`, run `npm test` (the copies, the manifest, the logo in the sidebar and on the sign-in page), then
   `npm run build`.
4. If `wata-logo.js` changed how it is played (`play()`, the `intro` attribute), `src/brand/wata-logo.d.ts`,
   `components/WataLogo.tsx` and `src/test/fakeWataLogo.ts` follow.

## Left to the operator

- The Telegram bot's picture: BotFather's `/setuserpic`, with `icone/wata-icone-512.png`.
- GitHub's social preview (the repository's Settings, then Social preview): `logo/wata-logo-1200.png`.
