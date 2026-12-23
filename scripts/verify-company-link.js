const assert = require('node:assert/strict');
const fs = require('node:fs');
const { JSDOM } = require('jsdom');

const html = fs.readFileSync('index.html', 'utf8');
const bundle = fs.readFileSync('assets/js/bundle.js', 'utf8');
const company = {
  id: '11111111-1111-1111-1111-111111111111',
  name: 'Pousada São José',
  nomeFantasia: 'Pousada São José',
  whatsapp: '12999998888',
};
const property = {
  id: '22222222-2222-2222-2222-222222222222',
  empresaId: company.id,
  empresaNome: company.name,
  empresaWhatsapp: company.whatsapp,
  name: 'Recanto Teste',
  location: 'Ubatuba',
  capacity: 4,
  bedrooms: 2,
  beds: 2,
  bathrooms: 1,
  amenities: [],
  images: [],
  available: true,
  dailyPrice: 200,
  minStay: 1,
};

const reply = (status, data) => ({
  status, ok: status >= 200 && status < 300, json: async () => data,
});
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
async function until(predicate) {
  for (let i = 0; i < 100; i++) {
    const result = predicate();
    if (result) return result;
    await wait(50);
  }
  throw new Error('Tempo esgotado aguardando a interface');
}

function open(path, withoutPhone = false) {
  const dom = new JSDOM(html, {
    url: 'http://localhost' + path, runScripts: 'outside-only', pretendToBeVisual: true,
  });
  const { window } = dom;
  const currentCompany = withoutPhone ? { ...company, whatsapp: '' } : company;
  const currentProperty = withoutPhone ? { ...property, empresaWhatsapp: '' } : property;
  const calls = [];
  window.HTMLMediaElement.prototype.load = () => {};
  window.HTMLMediaElement.prototype.play = async () => {};
  window.HTMLMediaElement.prototype.pause = () => {};
  window.fetch = async (input, options = {}) => {
    const url = new URL(String(input), window.location.href);
    const body = options.body ? JSON.parse(options.body) : null;
    calls.push({ url, body });
    if (url.pathname === '/api/empresa') {
      const name = url.searchParams.get('nome_fantasia');
      if (name === 'Duplicada') return reply(409, {});
      if (name === company.name || name === 'pousadasaojose' ||
          url.searchParams.get('whatsapp') === company.whatsapp) return reply(200, currentCompany);
      return reply(404, {});
    }
    if (url.pathname.endsWith('/disponibilidade')) return reply(200, { occupied: [], minStay: 1 });
    if (url.pathname.endsWith('/cotacao')) {
      return reply(200, { minStay: 1, regularNights: 3, dailySubtotal: 600, packages: [], cleaningFee: 0, total: 600 });
    }
    if (url.pathname === '/api/imoveis/links') return reply(200, [{
      id: currentProperty.id, name: currentProperty.name, empresaId: company.id,
    }]);
    if (url.pathname === `/api/imoveis/${currentProperty.id}`) return reply(200, currentProperty);
    if (url.pathname === '/api/imoveis') return reply(200, [currentProperty]);
    if (url.pathname === '/api/pontos-interesse') return reply(200, { categories: [], points: [] });
    if (url.pathname === '/api/clientes/lookup') return reply(404, {});
    if (url.pathname === '/api/clientes') return reply(201, { id: '33333333-3333-3333-3333-333333333333' });
    if (url.pathname === '/api/reservas') return reply(201, { id: '44444444-4444-4444-4444-444444444444' });
    return reply(404, {});
  };
  window.eval(bundle);
  const close = async () => {
    window.document.querySelectorAll('.modal-overlay').forEach((el) => el.remove());
    await wait(30);
    window.close();
  };
  return { window, doc: window.document, calls, close };
}

async function main() {
  for (const path of ['/Pousada%20S%C3%A3o%20Jos%C3%A9', '/pousadasaojose', '/12999998888']) {
    const page = open(path);
    await until(() => page.doc.querySelector('#apartmentsGrid .apt-card'));
    assert(page.calls.some(({ url }) => url.pathname === '/api/imoveis' &&
      url.searchParams.get('nome_fantasia') === company.name));
    assert(!page.calls.some(({ url }) => url.pathname === '/api/pontos-interesse'));
    assert(!page.calls.some(({ url }) => url.pathname === '/api/imoveis' && !url.search));
    assert(page.calls.some(({ url }) => url.pathname === '/api/imoveis/links'));
    assert.equal(page.doc.querySelector('.apt-empresa'), null);
    assert(page.doc.querySelector('[data-whatsapp-general]').href.includes('5512999998888'));
    await page.close();
  }

  const shared = open('/recantoteste');
  await until(() => shared.doc.querySelector('.modal-detail'));
  assert(shared.doc.body.classList.contains('shared-property-page'));
  await shared.close();

  const duplicate = open('/Duplicada');
  await until(() => duplicate.doc.querySelector('.shared-property-status')?.textContent.includes('mais de uma'));
  assert(!duplicate.calls.some(({ url }) => url.pathname === '/api/imoveis'));
  await duplicate.close();

  const noPhone = open('/pousadasaojose', true);
  await until(() => noPhone.doc.querySelector('#apartmentsGrid .apt-card'));
  assert(noPhone.doc.querySelector('[data-whatsapp-general]').hidden);
  await noPhone.close();

  const catalog = open('/');
  const card = await until(() => catalog.doc.querySelector('#apartmentsGrid .apt-card'));
  card.querySelector('[data-action="details"]').click();
  const rent = await until(() => catalog.doc.querySelector('[data-action="rent"]'));
  rent.click();
  const days = await until(() => {
    const available = catalog.doc.querySelectorAll('.modal-booking button.cal-day:not(:disabled)');
    return available.length >= 4 && available;
  });
  days[0].click();
  const endDays = catalog.doc.querySelectorAll('.modal-booking button.cal-day:not(:disabled)');
  endDays[3].click();
  const next = await until(() => {
    const button = catalog.doc.querySelector('.modal-booking [data-role="next"]');
    return button && !button.disabled && button;
  });
  next.click();
  catalog.doc.querySelector('.modal-booking [data-role="next"]').click();
  const register = await until(() => catalog.doc.querySelector('[data-choice="register"]'));
  register.click();
  const form = await until(() => catalog.doc.querySelector('#clientForm'));
  for (const [selector, value] of [['#cfCpf', '52998224725'], ['#cfNome', 'Cliente Teste'], ['#cfWhatsapp', '12981234567']]) {
    const input = form.querySelector(selector);
    input.value = value;
    input.dispatchEvent(new catalog.window.Event('input', { bubbles: true }));
  }
  form.dispatchEvent(new catalog.window.Event('submit', { bubbles: true, cancelable: true }));
  await until(() => catalog.calls.some(({ url }) => url.pathname === '/api/reservas'));
  for (const endpoint of ['/api/clientes', '/api/reservas']) {
    const call = catalog.calls.find(({ url }) => url.pathname === endpoint);
    assert.equal(call.body.empresaId, company.id);
  }
  assert(catalog.calls.some(({ url }) => url.pathname.endsWith('/disponibilidade') &&
    url.searchParams.get('empresa_id') === company.id));
  await catalog.close();
  console.log('PASS vínculo por nome fantasia, links antigos, imóvel compartilhado e reserva');
}

main().catch((error) => { console.error(error); process.exitCode = 1; });
