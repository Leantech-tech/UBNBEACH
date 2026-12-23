const assert = require('node:assert/strict');
const fs = require('node:fs');
const { JSDOM } = require('jsdom');

const html = fs.readFileSync('index.html', 'utf8');
const bundle = fs.readFileSync('assets/js/bundle.js', 'utf8');
const properties = [
  { id: 'apto-1', name: 'Casa Centro', location: 'Centro', capacity: 4, bedrooms: 2, beds: 2, bathrooms: 1, available: true },
  { id: 'apto-2', name: 'Casa Praia', location: 'Enseada', capacity: 6, bedrooms: 3, beds: 4, bathrooms: 2, available: true },
];
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function main() {
  const dom = new JSDOM(html, { url: 'http://localhost/', runScripts: 'outside-only', pretendToBeVisual: true });
  const { window } = dom;
  const { document } = window;
  window.HTMLMediaElement.prototype.load = () => {};
  window.HTMLMediaElement.prototype.play = async () => {};
  window.HTMLMediaElement.prototype.pause = () => {};
  window.fetch = async (url) => ({
    ok: true,
    json: async () => new URL(String(url), 'http://localhost').pathname === '/api/imoveis'
      ? properties : { categories: [], points: [] },
  });
  window.eval(bundle);
  await wait(100);
  assert.deepEqual(
    [...document.querySelectorAll('main section')].map((section) => section.id || '(cta)'),
    ['inicio', 'leantechPromo', 'como-funciona', 'apartamentos', '(cta)']
  );
  assert.equal(document.querySelectorAll('#apartmentsGrid .apt-card').length, 2);
  const name = document.querySelector('#aptFilterName');
  name.value = 'Praia';
  name.dispatchEvent(new window.Event('input', { bubbles: true }));
  assert.equal(document.querySelectorAll('#apartmentsGrid .apt-card').length, 1);
  document.querySelector('#apartmentsGrid [data-action="details"]').click();
  assert.equal(document.querySelector('.modal-detail .detail-head h3').textContent, 'Casa Praia');
  document.querySelector('.modal-close').click();
  await wait(350);
  assert.equal(document.querySelector('.modal-detail'), null);
  document.querySelector('#aptFilters').reset();
  await wait(20);
  assert.equal(document.querySelectorAll('#apartmentsGrid .apt-card').length, 2);
  window.close();
  console.log('PASS seções, filtro de imóveis e detalhes');
}

main().catch((error) => { console.error(error); process.exitCode = 1; });
