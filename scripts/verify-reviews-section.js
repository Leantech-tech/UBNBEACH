const assert = require('node:assert/strict');
const fs = require('node:fs');
const { buildSync } = require('esbuild');
const { JSDOM } = require('jsdom');
const bundle = buildSync({ entryPoints: ['assets/js/reviews.js'], bundle: true,
  format: 'iife', globalName: 'Reviews', write: false }).outputFiles[0].text;
const ids = ['11111111-1111-1111-1111-111111111111', '22222222-2222-2222-2222-222222222222'];
const wait = () => new Promise((resolve) => setTimeout(resolve, 10));
async function until(predicate) {
  for (let i = 0; i < 100; i++) { if (predicate()) return; await wait(); }
  throw new Error('Avaliações não chegaram ao estado esperado');
}

async function main() {
  const dom = new JSDOM(fs.readFileSync('index.html', 'utf8'), {
    url: 'https://example.test/', runScripts: 'outside-only', pretendToBeVisual: true,
  });
  const { window } = dom;
  const doc = window.document;
  let intersect;
  window.IntersectionObserver = class {
    constructor(callback) { intersect = callback; }
    observe() {}
    disconnect() {}
  };
  window.HTMLElement.prototype.scrollIntoView = () => {};
  const calls = [];
  let finishFirst;
  const first = new Promise((resolve) => { finishFirst = resolve; });
  window.fetch = async (input, options = {}) => {
    const url = String(input);
    calls.push({ url, options });
    const isFirst = url.includes(ids[0]);
    if (isFirst) await first;
    const nome = isFirst ? 'Antigo' : 'Atual';
    const data = url.endsWith('/avaliacoes-google')
      ? { enabled: true, available: true, companyName: nome, total: 8, media: 4.8,
          avaliacoes: [{ id: 'g', nome: 'Google ' + nome, nota: 5 }] }
      : { total: 1, media: 4, distribuicao: { 4: 1 },
          avaliacoes: [{ nome: 'Site ' + nome, nota: 4, comentario: '<b>Seguro</b>' }] };
    return { ok: true, json: async () => data };
  };
  window.eval(bundle);
  window.Reviews.initReviewsSection(ids.map((id, i) => ({ id: 'property-' + i, empresaId: id, empresaNome: 'Empresa ' + i })));
  assert.equal(calls.length, 0, 'Não carrega avaliações antes da seção entrar em vista');
  intersect([{ isIntersecting: true }]);
  assert.equal(calls.length, 2, 'Busca somente o imóvel selecionado');
  const picker = doc.getElementById('reviewCompany');
  picker.value = ids[1];
  picker.dispatchEvent(new window.Event('change'));
  await until(() => doc.querySelector('.review-item')?.textContent.includes('Site Atual'));
  assert.equal(doc.querySelectorAll('.review-item').length, 1);
  assert.equal(doc.querySelector('.review-text b'), null);
  doc.querySelector('[data-review-source="google"]').click();
  assert.match(doc.querySelector('.reviews-list').textContent, /Google Atual/);
  assert(!doc.querySelector('.reviews-list').textContent.includes('Site Atual'));
  finishFirst();
  await wait();
  assert(!doc.querySelector('.reviews-inline').textContent.includes('Antigo'), 'Resposta atrasada não troca o imóvel atual');
  doc.querySelector('.review-compose').open = true;
  doc.querySelector('#section-newRatingStars [data-value="5"]').click();
  doc.getElementById('section-nomeInput').value = 'Visitante';
  doc.getElementById('section-reviewForm').dispatchEvent(new window.Event('submit', { cancelable: true }));
  await until(() => calls.some(({ options }) => options.method === 'POST'));
  assert(calls.find(({ options }) => options.method === 'POST').url.includes(ids[1]));
  const count = calls.length;
  window.Reviews.showReviewsSection(ids[1]);
  assert.equal(calls.length, count, 'Voltar ao mesmo imóvel não consulta novamente');
  const allIds = [...doc.querySelectorAll('[id]')].map((el) => el.id);
  assert.equal(new Set(allIds).size, allIds.length);
  dom.window.close();
  console.log('Seção de avaliações: carregamento sob demanda, origens, troca de imóvel e envio verificados.');
}
main().catch((error) => { console.error(error); process.exitCode = 1; });
