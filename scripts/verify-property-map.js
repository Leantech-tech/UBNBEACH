const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM } = require('jsdom');

const dom = new JSDOM('<div class="detail-map-frame"></div>');
global.window = dom.window;
global.document = dom.window.document;

let resized;
window.ResizeObserver = class {
  constructor(callback) { resized = callback; }
  observe() {}
  disconnect() {}
};

const frame = document.querySelector('.detail-map-frame');
let width = 300;
let height = 225;
Object.defineProperties(frame, {
  clientWidth: { get: () => width },
  clientHeight: { get: () => height },
});

function assertCovered() {
  const tiles = [...frame.querySelectorAll('.detail-map-tile')];
  assert.ok(tiles.length > 0 && tiles.length <= 9);
  const positions = tiles.map((tile) => {
    assert.match(tile.src, /^https:\/\/tile\.openstreetmap\.org\/\d+\/\d+\/\d+\.png$/);
    const match = tile.style.transform.match(/translate\((-?\d+)px, (-?\d+)px\)/);
    assert.ok(match);
    return [Number(match[1]), Number(match[2])];
  });
  const xs = positions.map(([x]) => x);
  const ys = positions.map(([, y]) => y);
  assert.ok(Math.min(...xs) <= 0 && Math.max(...xs) + 256 >= width);
  assert.ok(Math.min(...ys) <= 0 && Math.max(...ys) + 256 >= height);
}

(async () => {
  const source = fs.readFileSync(path.join(__dirname, '../assets/js/property-map.js'), 'utf8');
  const { renderPropertyMap } = await import(`data:text/javascript;base64,${Buffer.from(source).toString('base64')}`);
  const cleanup = renderPropertyMap(frame, -23.4847397, -45.1033546);
  assert.equal(frame.querySelectorAll('iframe').length, 0);
  assertCovered();

  width = 180;
  height = 240;
  resized();
  assertCovered();

  width = 500;
  height = 300;
  resized();
  assertCovered();

  frame.querySelector('[data-map-zoom="in"]').click();
  assert.ok([...frame.querySelectorAll('.detail-map-tile')].every((tile) => tile.src.includes('/17/')));
  assertCovered();
  cleanup();
  console.log('Mini mapa cobre o card em três tamanhos e ajusta o zoom.');
})().catch((error) => { console.error(error); process.exitCode = 1; });
