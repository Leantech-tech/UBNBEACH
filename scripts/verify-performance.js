const assert = require('node:assert/strict');
const fs = require('node:fs');
const { JSDOM } = require('jsdom');

const companyId = '11111111-1111-1111-1111-111111111111';
const propertyId = '22222222-2222-2222-2222-222222222222';
const otherId = '33333333-3333-3333-3333-333333333333';
const company = { id: companyId, name: 'Empresa A', nomeFantasia: 'Empresa A' };
const summary = {
  id: propertyId, empresaId: companyId, name: 'Casa', location: 'Ubatuba',
  capacity: 4, bedrooms: 2, beds: 2, bathrooms: 1, available: true,
  images: ['/capa.jpg'], imageDetails: [{ url: '/capa.jpg', caption: 'Sala' }],
};
const detail = {
  ...summary, images: ['/capa.jpg', '/quarto.jpg'],
  imageDetails: [...summary.imageDetails, { url: '/quarto.jpg', caption: 'Quarto' }],
};
const reply = (data) => ({ ok: true, status: 200, json: async () => data });
const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function until(predicate) {
  for (let i = 0; i < 100; i++) {
    if (predicate()) return;
    await delay(20);
  }
  throw new Error('Tempo esgotado');
}

async function main() {
  const dom = new JSDOM(fs.readFileSync('index.html', 'utf8'), {
    url: 'http://localhost/empresa-a', runScripts: 'outside-only', pretendToBeVisual: true,
  });
  const { window } = dom;
  const { document } = window;
  Object.defineProperty(window.navigator, 'connection', { value: { saveData: false } });
  window.HTMLMediaElement.prototype.load = () => {};
  let playCalls = 0;
  let startIdleWork;
  window.requestIdleCallback = (callback) => { startIdleWork = callback; return 1; };
  window.HTMLMediaElement.prototype.play = async () => { playCalls++; };
  window.HTMLMediaElement.prototype.pause = () => {};
  const calls = [];
  let resolveLinks;
  const links = new Promise((resolve) => { resolveLinks = resolve; });
  window.fetch = async (input) => {
    const url = new URL(String(input), window.location.href);
    calls.push(url);
    if (url.pathname === '/api/empresa') return reply(company);
    if (url.pathname === '/api/imoveis/links') return reply(await links);
    if (url.pathname === '/api/imoveis') return reply([summary]);
    if (url.pathname === `/api/imoveis/${propertyId}`) return reply(detail);
    throw new Error('Consulta inesperada: ' + url);
  };
  window.eval(fs.readFileSync('assets/js/bundle.js', 'utf8'));
  await until(() => document.querySelector('.apt-card'));
  assert(calls.some((url) => url.pathname === '/api/imoveis' && url.searchParams.get('resumo') === '1'));
  assert(!calls.some((url) => url.pathname === '/api/pontos-interesse'));
  assert(!calls.some((url) => url.pathname === '/api/imoveis' && !url.search));
  assert(!calls.some((url) => url.pathname === `/api/imoveis/${propertyId}`));

  resolveLinks([summary, { id: otherId, name: 'Casa', empresaId: 'outra' }]);
  document.querySelector('.apt-card [data-action="details"]').click();
  await until(() => document.querySelector('.modal-detail'));
  assert(calls.some((url) => url.pathname === `/api/imoveis/${propertyId}` &&
    url.searchParams.get('empresa_id') === companyId));
  assert(document.querySelector('[data-property-link]').value.endsWith('/casa-' + propertyId.replaceAll('-', '')));
  document.querySelector('[data-gallery-open]').click();
  assert(document.body.textContent.includes('2 fotos'));

  const source = document.querySelector('.hero-bg source');
  assert(source.hasAttribute('data-src'));
  assert(!source.hasAttribute('src'), 'vídeo pesado aguarda o carregamento inicial');
  assert.equal(document.querySelector('[data-hero-video-toggle]'), null);
  assert.equal(playCalls, 0);
  startIdleWork();
  assert(source.hasAttribute('src'));
  assert(playCalls > 0);
  document.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  document.querySelector('.modal-detail .modal-close').click();
  await delay(350);
  window.close();
  console.log('PASS catálogo leve, detalhes sob demanda, links e vídeo automático');
}

main().catch((error) => { console.error(error); process.exitCode = 1; });
