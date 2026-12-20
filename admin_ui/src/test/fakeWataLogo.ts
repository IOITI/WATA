// A stand-in for the logo kit's <wata-logo> (src/brand/wata-logo.js) in every test, put in its place by setup.ts.
// jsdom applies the stylesheet of an element's shadow root to the whole document, where a browser keeps it inside: the
// kit's `svg { display: block }` would reach every icon of a page, and change how a control's name is read around one
// ("Operations , with something wrong"). It records what was played, as fakeCharts.ts records what was drawn;
// brand.test.ts runs the kit's own file.

export const played: { logo: Element; mode: string }[] = []

class FakeWataLogo extends HTMLElement {
  connectedCallback() {
    if (this.hasAttribute('intro')) played.push({ logo: this, mode: 'intro' })
  }

  play(mode = 'hover') {
    played.push({ logo: this, mode })
  }
}

if (!customElements.get('wata-logo')) customElements.define('wata-logo', FakeWataLogo)

export default FakeWataLogo

export function resetPlayed() {
  played.length = 0
}
