# Kit logo wata

Logo final : l'orbite remplie par le graphique, la grille de précision, « wata » en relief et l'étoile, le tout dans un contour crème façon autocollant. Grâce à ce contour, le même logo se lit sur fond sombre comme sur fond clair.

## Contenu

| Dossier | Fichiers | Usage |
|---|---|---|
| `logo/` | `wata-logo.svg`, `wata-logo.png` (2400×1600), `wata-logo-1200.png` (1200×800) | Logo final, fond transparent. Le SVG est vectorisé : il s'affiche correctement sans installer la police. |
| `icone/` | `wata-icone.svg`, `wata-icone-1024/512/192.png` | Icône d'app : grande pastille crème sur fond rose, avec la grille, la courbe jaune, le « w » en relief et l'étoile au bout de la courbe. Tuile aux coins arrondis, fond transparent. |
| | `favicon.ico` (16, 32, 48 px), `favicon.svg` | Onglet du navigateur. Version simplifiée (la pastille seule, « w » agrandi, sans grille ni étoile) pour rester lisible en 16 px, sur onglet clair comme sombre. |
| | `apple-touch-icon.png` (180 px), `wata-icone-maskable-512.png` | Écran d'accueil iPhone / Android : plein cadre, le système arrondit les coins. La version « maskable » garde tout dans la zone sûre d'Android. |
| | `wata-icone-app-store-1024.png`, `wata-icone-google-play-512.png` | Fiches App Store et Google Play, si l'appli y est publiée : carrés plein cadre, sRGB. Le fichier App Store n'a aucune transparence (pas de canal alpha) ; le fichier Google Play est un PNG 32 bits opaque de moins de 1 Mo. Chaque store arrondit lui-même les coins, Google Play ajoute aussi l'ombre : n'en mets pas dans le fichier. |
| `animation/` | `wata-animation-carre.mp4` (1080×1080), `wata-animation-carre.gif` (720×720) | Réseaux sociaux. |
| | `wata-animation-16x9.mp4` (1920×1080), `wata-animation-16x9.gif` (960×540) | Vidéo, présentation. |
| `web/` | `wata-logo.js`, `wata-logo-demo.html` | Logo animé au survol pour l'appli web. |

Les vidéos durent 3 s : l'animation (2 s) puis 1 s sur le logo final, sur fond bleu nuit.

## Repères de marque

- Bleu nuit `#000B24` (contours, relief, étoile, fonds) · Rose `#FFB3D4` (lettres, fond de l'icône) · Jaune `#FFB317` (graphique) · Crème `#EFEEE9` (intérieur de l'orbite, contour autocollant) · Bleu `#0A63E8` (accent)
- Police : Anybody, Expanded Black Italic (largeur 150, graisse 900), Google Fonts, licence OFL (usage commercial autorisé). Dans tous les fichiers du kit, les lettres sont déjà vectorisées.

## Logo animé dans l'appli web

`wata-logo.js` est un composant web autonome (`<wata-logo>`). Il n'a aucune dépendance, ne charge pas de police et marche avec React, Vue, Svelte ou du HTML simple.

```html
<script type="module" src="/wata-logo.js"></script>

<wata-logo></wata-logo>                       <!-- fixe, s'anime au survol -->
<wata-logo intro></wata-logo>                 <!-- + animation complète (2 s) à l'affichage -->
<wata-logo style="width:140px"></wata-logo>   <!-- taille libre, 220 px par défaut -->
```

- Au survol (ou au focus clavier), en 1,2 s : le logo s'enfonce légèrement comme un autocollant qu'on presse, l'étoile fait un tour d'orbite, la courbe plonge puis rejaillit jusqu'à elle, l'étoile éclate et les lettres rebondissent une à une. Le logo ne disparaît jamais.
- `document.querySelector('wata-logo').play('intro')` rejoue l'intro par code.
- Si l'utilisateur a activé « réduire les animations » sur son système, le logo reste fixe.

Ouvre `wata-logo-demo.html` dans un navigateur, sur ordinateur, pour tester le survol. Un bouton y bascule entre fond sombre et fond clair.

### Favicon et icônes (dans le `<head>`)

```html
<link rel="icon" href="/favicon.ico" sizes="any">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<meta name="theme-color" content="#000B24">
```

### Prompt pour Claude Code

```
Replace the wata brand assets in the web app with the new kit.

1. Copy `web/wata-logo.js` into the app's static/public assets, replacing any previous
   version. It is a framework-free web component (`<wata-logo>`) with no dependencies
   and no font to load. Do not modify it.
2. Import it once from the app entry point (e.g. `import './wata-logo.js'`).
3. Use `<wata-logo style="width:140px"></wata-logo>` as the logo in the top navigation,
   inside the existing home link. It animates on hover by itself. Keep the link's
   accessible name ("wata"). The logo has a cream sticker outline, so it works on both
   dark and light backgrounds.
4. If the project uses TypeScript with JSX, declare `wata-logo` as an intrinsic element
   (HTMLAttributes plus an optional boolean `intro`) so it type-checks.
5. Copy `icone/favicon.ico`, `icone/favicon.svg` and `icone/apple-touch-icon.png` to the
   public folder, replacing the old files, and make sure the HTML head has the matching
   <link> tags plus <meta name="theme-color" content="#000B24">.
6. If there is a web manifest, use `wata-icone-192.png`, `wata-icone-512.png` and
   `wata-icone-maskable-512.png` (purpose "maskable"), with theme_color and
   background_color set to #000B24.
7. Run the app, hard-refresh to bypass the favicon cache, and confirm the logo renders in
   the navigation and animates on hover.
```
