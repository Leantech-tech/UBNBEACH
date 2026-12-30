const assert = require('node:assert/strict');
const { buildSync } = require('esbuild');
const { JSDOM } = require('jsdom');

const bundle = buildSync({
  entryPoints: ['assets/js/reviews.js'], bundle: true, format: 'iife',
  globalName: 'ReviewModule', write: false,
}).outputFiles[0].text;
const id = '22222222-2222-2222-2222-222222222222';
const reply = (status, data) => ({ ok: status >= 200 && status < 300, status, json: async () => data });
const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function until(predicate) {
  for (let i = 0; i < 100; i++) {
    if (predicate()) return;
    await wait(10);
  }
  throw new Error('Tempo esgotado aguardando avaliações');
}

function open(googleAvailable = true, placesReply = null) {
  const dom = new JSDOM('<div id="modal-root"></div>', {
    url: 'https://example.test/', runScripts: 'outside-only', pretendToBeVisual: true,
  });
  const { window } = dom;
  const calls = [];
  const local = [{ id: 'local', nome: '<img src=x>', nota: 4, comentario: '<script>bad()</script>', data: '2026-01-01T12:00:00Z' }];
  window.fetch = async (input, options = {}) => {
    const url = new URL(input, window.location.href);
    calls.push({ url, options });
    if (url.pathname.endsWith('/avaliacoes-google')) {
      if (placesReply) return reply(placesReply.status, placesReply.data);
      if (!googleAvailable) return reply(503, { enabled: true, available: false });
      const page = url.searchParams.get('pagina');
      return reply(200, {
        enabled: true, available: true, companyName: 'Empresa A', media: 4.5, total: 2,
        reviewUrl: 'https://g.page/r/example/review', mapsUrl: 'https://www.google.com/maps/example',
        avaliacoes: page
          ? [{ id: 'g2', nome: 'Bia', nota: 4, data: '2025-12-01T12:00:00Z' }]
          : [{ id: 'g1', nome: 'Ana', nota: 5, comentario: '<b>Bom</b>', data: '2026-02-01T12:00:00Z' }],
        nextPageToken: page ? '' : 'next & page',
      });
    }
    if (url.pathname.endsWith('/avaliacoes') && options.method === 'POST') {
      const body = JSON.parse(options.body);
      local.push({ ...body, id: 'new', data: '2026-03-01T12:00:00Z' });
      return reply(201, { id: 'new' });
    }
    if (url.pathname.endsWith('/avaliacoes')) {
      return reply(200, { media: 4, total: local.length, distribuicao: { 4: local.length }, avaliacoes: local });
    }
    return reply(404, {});
  };
  window.eval(bundle);
  window.ReviewModule.openReviewsModal(id, 'Imóvel <Teste>');
  return { dom, window, doc: window.document, calls };
}

async function main() {
  const page = open();
  await until(() => page.doc.querySelectorAll('.review-item').length === 2);
  assert.match(page.doc.querySelector('.review-item').textContent, /Ana/);
  assert.match(page.doc.querySelector('#reviewsList').textContent, /Google · Empresa A/);
  const combinedSummary = page.doc.querySelector('#reviewsSummary').textContent;
  assert.match(combinedSummary, /Avaliações do site e do Google/);
  assert.match(combinedSummary, /4,3/);
  assert.match(combinedSummary, /3 avaliações/);
  assert.match(combinedSummary, /Média do site: 4,0 \(1 avaliação\)/);
  assert.match(combinedSummary, /Média do Google: 4,5 \(2 avaliações\)/);
  assert(!page.doc.body.textContent.includes('Avaliar no Google'));
  const googleButton = page.doc.querySelector('#googleReviewsAction a');
  assert.equal(googleButton.textContent, 'Avaliações do Google');
  assert.equal(googleButton.getAttribute('href'), 'https://www.google.com/maps/example');
  assert.equal(googleButton.getAttribute('target'), '_blank');
  assert.equal(page.doc.querySelector('#reviewsList img, #reviewsList script, #reviewsList b'), null);
  assert.match(page.doc.querySelector('#reviewsList').textContent, /<script>bad\(\)<\/script>/);
  page.doc.querySelector('[data-more-google]').click();
  await until(() => page.doc.querySelectorAll('.review-item').length === 3);
  assert(page.calls.some(({ url }) => url.searchParams.get('pagina') === 'next & page'));
  page.doc.querySelector('#newRatingStars [data-value="5"]').click();
  page.doc.querySelector('#nomeInput').value = 'Carla';
  page.doc.querySelector('#comentarioInput').value = 'Gostei';
  page.doc.querySelector('#reviewForm').dispatchEvent(new page.window.Event('submit', { bubbles: true, cancelable: true }));
  await until(() => page.doc.querySelector('#reviewFormStatus').textContent.includes('sucesso'));
  const posts = page.calls.filter(({ options }) => options.method === 'POST');
  assert.equal(posts.length, 1);
  assert(posts[0].url.pathname.endsWith('/avaliacoes'));
  assert.deepEqual(JSON.parse(posts[0].options.body), { nome: 'Carla', nota: 5, comentario: 'Gostei' });
  await until(() => page.doc.querySelectorAll('.review-item').length === 4);
  page.dom.window.close();

  const offline = open(false);
  await until(() => offline.doc.querySelector('.review-item') && offline.doc.querySelector('[data-retry-google]'));
  assert.match(offline.doc.querySelector('#reviewsList').textContent, /Site · Imóvel/);
  offline.dom.window.close();

  const places = open(true, { status: 200, data: {
    source: 'places', enabled: true, available: true, companyName: 'Recanto Uba', media: 4.8, total: 45,
    mapsUrl: 'https://maps.google.com/?cid=1', reviewUrl: 'https://search.google.com/local/writereview?placeid=abc',
    avaliacoes: [{ id: 'p1', nome: '<Ana>', nota: 5, comentario: '<script>bad()</script>',
      authorUrl: 'https://www.google.com/maps/contrib/1', authorPhotoUrl: 'https://lh3.googleusercontent.com/a/1',
      sourceUrl: 'https://maps.google.com/review/1', data: '2026-03-01T12:00:00Z' }],
  }});
  await until(() => places.doc.querySelector('.review-author img'));
  assert.match(places.doc.querySelector('#reviewsList').textContent, /Google Maps/);
  assert.match(places.doc.querySelector('#reviewsControls').textContent, /selecionadas por relev/);
  const placesSummary = places.doc.querySelector('#reviewsSummary').textContent;
  assert.match(placesSummary, /Avaliações do site e do Google/);
  assert.match(placesSummary, /4,8/);
  assert.match(placesSummary, /46 avaliações/);
  assert.match(placesSummary, /Média do site: 4,0 \(1 avaliação\)/);
  assert.match(placesSummary, /Média do Google: 4,8 \(45 avaliações\)/);
  assert(places.doc.querySelector('.review-original[href="https://maps.google.com/review/1"]'));
  assert.equal(places.doc.querySelector('#reviewsList script'), null);
  assert.equal(places.doc.querySelector('[data-more-google]'), null);
  places.dom.window.close();

  for (const [status, limited, message] of [[200, false, null], [429, true, /limite mensal/]]) {
    const fallback = open(true, { status, data: { source: 'places', enabled: true, available: false, limited,
      companyName: 'Recanto Uba', mapsUrl: 'https://maps.google.com/?cid=1' } });
    await until(() => message
      ? message.test(fallback.doc.querySelector('#reviewsControls').textContent)
      : fallback.doc.querySelector('.review-item'));
    assert(!/Google Maps · Recanto Uba|Consulte as avaliações/.test(fallback.doc.querySelector('#reviewsSummary').textContent));
    assert.match(fallback.doc.querySelector('#reviewsSummary').textContent, /Avaliações deste imóvel no site/);
    assert.equal(fallback.doc.querySelector('.google-review-summary'), null);
    assert.equal(fallback.doc.querySelector('.google-review-links'), null);
    assert(!fallback.doc.body.textContent.includes('Ver avaliações no Google Maps'));
    assert(!fallback.doc.body.textContent.includes('Avaliar no Google'));
    const fallbackButton = fallback.doc.querySelector('#googleReviewsAction a');
    assert.equal(fallbackButton.textContent, 'Avaliações do Google');
    assert(fallbackButton.getAttribute('href').startsWith('https://maps.google.com/'));
    fallback.dom.window.close();
  }
  console.log('Avaliações verificadas.');
}

main().catch((err) => { console.error(err); process.exitCode = 1; });
