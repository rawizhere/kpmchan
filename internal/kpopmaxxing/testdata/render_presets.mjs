// Renders Go slides with the real player presets over a minimal DOM.
class Node {
  constructor() { this.children = []; this.textContent = ''; this.className = ''; this.dataset = {}; this.style = { setProperty() {} }; }
  get classList() { return { add: (c) => { this.className += ` ${c}`; } }; }
  append(...nodes) { this.children.push(...nodes); }
  text() { return [this.textContent, ...this.children.map((c) => c.text())].filter(Boolean).join('|'); }
}
globalThis.document = { documentElement: { lang: 'en' }, createElement: () => new Node() };

const { PRESETS, renderPreset } = await import(process.argv[2]);
let input = '';
for await (const chunk of process.stdin) input += chunk;
const rendered = JSON.parse(input).map((slide) => {
  const root = new Node();
  renderPreset(slide.preset, { root, slide }, slide.payload || {});
  return root.text();
});
process.stdout.write(JSON.stringify({ names: Object.keys(PRESETS), rendered }));
