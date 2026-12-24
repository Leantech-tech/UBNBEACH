import { openModal } from './modal.js';

const starFilled = `<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z"/></svg>`;
const starEmpty = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true"><path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z"/></svg>`;

function starsHTML(nota, interactive = false) {
  const buttons = [1, 2, 3, 4, 5].map((n) => `
    <button type="button" class="star-btn ${n <= nota ? 'filled' : ''}" data-value="${n}"
      ${interactive ? 'aria-pressed="false"' : 'disabled'} aria-label="${n} estrela${n > 1 ? 's' : ''}">
      ${n <= nota ? starFilled : starEmpty}
    </button>
  `).join('');
  return `<div class="stars${interactive ? ' interactive' : ''}">${buttons}</div>`;
}

function escapeReviewText(value) {
  return String(value ?? '').replace(/[&<>"']/g, (char) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  })[char]);
}

function formatDateBR(iso) {
  const date = new Date(iso);
  if (!iso || Number.isNaN(date.getTime())) return '';
  return date.toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit', year: 'numeric' });
}

function safeGoogleLink(value) {
  try {
    const url = new URL(value);
    const host = url.hostname.toLowerCase();
    if (url.protocol !== 'https:' || url.username || url.password || url.port) return '';
    if (host === 'google.com' || host.endsWith('.google.com') ||
        host === 'google.com.br' || host.endsWith('.google.com.br') ||
        host === 'g.page' || host === 'maps.app.goo.gl') return url.href;
  } catch { /* Link ausente ou inválido. */ }
  return '';
}

function safePlacesPhoto(value) {
  try {
    const url = new URL(value);
    const host = url.hostname.toLowerCase();
    if (url.protocol === 'https:' && !url.username && !url.password && !url.port &&
        (host === 'googleusercontent.com' || host.endsWith('.googleusercontent.com') ||
         host === 'ggpht.com' || host.endsWith('.ggpht.com'))) return url.href;
  } catch { /* Foto ausente ou inválida. */ }
  return '';
}

function safeAttributionLink(value) {
  try {
    const url = new URL(value);
    if (url.protocol === 'https:' && !url.username && !url.password && !url.port) return url.href;
  } catch { /* Link ausente ou inválido. */ }
  return '';
}

function reviewItemHTML(review, source, isPlaces = false) {
  const date = formatDateBR(review.data);
  const nota = Math.max(1, Math.min(5, Number(review.nota) || 1));
  const authorUrl = isPlaces ? safeGoogleLink(review.authorUrl) : '';
  const photoUrl = isPlaces ? safePlacesPhoto(review.authorPhotoUrl) : '';
  const sourceUrl = isPlaces ? safeGoogleLink(review.sourceUrl) : '';
  const author = escapeReviewText(review.nome);
  return `
    <article class="review-item">
      <header class="review-header">
        <div class="review-author">
          ${photoUrl ? `<img src="${escapeReviewText(photoUrl)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ''}
          <strong>${authorUrl ? `<a href="${escapeReviewText(authorUrl)}" target="_blank" rel="noopener noreferrer">${author}</a>` : author}</strong>
        </div>
        ${date ? `<time>${date}</time>` : ''}
      </header>
      <div class="review-stars">${starsHTML(nota)}</div>
      <span class="review-source" ${isPlaces ? 'translate="no"' : ''}>${escapeReviewText(source)}</span>
      ${review.comentario ? `<p class="review-text">${escapeReviewText(review.comentario)}</p>` : ''}
      ${sourceUrl ? `<a class="review-original" href="${escapeReviewText(sourceUrl)}" target="_blank" rel="noopener noreferrer">Ver avaliação no Google Maps</a>` : ''}
    </article>
  `;
}

function distributionHTML(dist, total) {
  const bars = [5, 4, 3, 2, 1].map((n) => {
    const count = Number(dist[n]) || 0;
    const pct = total ? Math.min(100, Math.max(0, (count / total) * 100)) : 0;
    return `
      <div class="dist-row">
        <span class="dist-label">${n} <span class="star-icon">${starFilled}</span></span>
        <div class="dist-bar"><span style="width:${pct}%"></span></div>
        <span class="dist-count">${count}</span>
      </div>`;
  }).join('');
  return `<div class="review-distribuicao">${bars}</div>`;
}

const countLabel = (n) => `${n} ${n === 1 ? 'avaliação' : 'avaliações'}`;
const scoreLabel = (n) => n.toFixed(1).replace('.', ',');

export function initReviewsSection(apartments) {
  const section = document.getElementById('avaliacoes');
  const select = document.getElementById('reviewCompany');
  const content = document.getElementById('reviewSectionContent');
  if (!section || !select || !content || section.hidden) return;
  const companies = new Map();
  apartments.forEach((apartment) => {
    const id = apartment.empresaId || apartment.empresaNome || apartment.id;
    if (!companies.has(String(id))) companies.set(String(id), {
      id: String(id), name: apartment.empresaNome || apartment.name,
      googleId: apartment.empresaId || apartment.id,
    });
  });
  const list = [...companies.values()];
  select.replaceChildren(...list.map((company) => {
    const option = document.createElement('option');
    option.value = company.id;
    option.textContent = company.name;
    option.dataset.googleId = company.googleId;
    return option;
  }));
  select.disabled = !apartments.length;
  if (!apartments.length) {
    content.innerHTML = '<p class="review-empty">As avaliações aparecerão aqui quando houver empresas cadastradas.</p>';
    return;
  }
  let loadedId = '';
  const load = () => {
    const company = list.find((item) => item.id === select.value);
    if (!company || loadedId === select.value) return;
    loadedId = select.value;
    createReviewsView(company.googleId, company.name, { container: content, companyId: company.id });
  };
  select.onchange = load;
  // A abertura do catálogo não consulta as avaliações de todos os imóveis.
  if ('IntersectionObserver' in window) {
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) {
        observer.disconnect();
        load();
      }
    }, { rootMargin: '150px' });
    observer.observe(section);
  } else {
    load();
  }
}

export function showReviewsSection(empresaId) {
  const section = document.getElementById('avaliacoes');
  const select = document.getElementById('reviewCompany');
  if (!section || section.hidden || !select ||
      !Array.from(select.options).some((option) => option.value === String(empresaId))) return false;
  select.value = empresaId;
  select.dispatchEvent(new Event('change', { bubbles: true }));
  section.scrollIntoView({ behavior: 'smooth', block: 'start' });
  select.focus({ preventScroll: true });
  return true;
}

export function openReviewsModal(imovelId, imovelName, onClose, empresaId) {
  createReviewsView(imovelId, imovelName, { onClose, companyId: empresaId || imovelId });
}

function createReviewsView(imovelId, imovelName, { onClose, container, companyId } = {}) {
  const inline = Boolean(container);
  const prefix = inline ? 'section-' : '';
  let selectedSource = 'site';
  let localData = null;
  let localState = 'loading';
  let googleData = null;
  let googleState = 'loading';
  let googleReviews = [];
  let loadingMore = false;
  let selectedRating = 0;

  const html = `
    <div class="reviews-modal">
      <header class="reviews-header" ${inline ? 'hidden' : ''}>
        <h3>Avaliações <span class="reviews-property">${escapeReviewText(imovelName)}</span></h3>
      </header>
      <div class="reviews-body">
        <section id="reviewsSummary" class="reviews-summary-section" aria-live="polite"></section>
        ${inline ? '<details class="review-compose"><summary>Escrever uma avaliação neste imóvel <span aria-hidden="true">＋</span></summary>' : ''}
        <section class="reviews-form-section">
          <h4>Deixe sua avaliação</h4>
          <p class="review-notice">Sua avaliação será publicada para esta empresa no site.</p>
          <form id="reviewForm" class="review-form">
            <div class="form-group">
              <label>Sua nota</label>
              <div id="newRatingStars">${starsHTML(0, true)}</div>
              <input type="hidden" name="nota" id="notaInput">
            </div>
            <div class="form-group">
              <label for="nomeInput">Seu nome <span class="required">*</span></label>
              <input type="text" id="nomeInput" name="nome" required maxlength="100" placeholder="Como você quer ser identificado">
            </div>
            <div class="form-group">
              <label for="comentarioInput">Seu comentário (opcional)</label>
              <textarea id="comentarioInput" name="comentario" rows="3" maxlength="500" placeholder="Conte sua experiência..."></textarea>
            </div>
            <button type="submit" class="btn btn-primary">Enviar avaliação</button>
            <p class="review-notice" id="reviewFormStatus" role="status" aria-live="polite"></p>
          </form>
        </section>
        ${inline ? '</details>' : ''}
        <section class="reviews-list-section">
          <h4>O que dizem os clientes</h4>
          ${inline ? `<div class="review-source-filter" role="group" aria-label="Origem das avaliações">
            <button type="button" data-review-source="site" aria-pressed="true">No site</button>
            <button type="button" data-review-source="google" aria-pressed="false">No Google</button>
          </div>` : ''}
          <div id="reviewsList" class="reviews-list"></div>
          <div id="reviewsControls" class="review-controls"></div>
        </section>
      </div>
    </div>`;

  let modal;
  if (inline) {
    const body = document.createElement('div');
    body.className = 'reviews-inline';
    body.innerHTML = html.replace(/\b(id|for)="([^"]+)"/g, (_, attr, id) => `${attr}="${prefix}${id}"`);
    container.replaceChildren(body);
    modal = { body };
  } else {
    modal = openModal(html, { variant: 'modal-reviews', onBeforeClose: onClose });
  }
  const find = (id) => modal.body.querySelector(`#${prefix}${id}`);
  let loadVersion = 0;

  function render() {
    const summary = find('reviewsSummary');
    const list = find('reviewsList');
    const controls = find('reviewsControls');
    const media = Number(localData?.media) || 0;
    const total = Number(localData?.total) || 0;
    const localSummary = localState === 'ready' ? `
      <div class="review-summary-label">Avaliações da empresa no site</div>
      <div class="review-summary">
        <div class="review-score">
          <span class="score-value">${total ? scoreLabel(media) : '—'}</span>
          <div class="score-stars">${starsHTML(Math.round(media))}</div>
          <span class="score-total">${countLabel(total)}</span>
        </div>
        ${distributionHTML(localData.distribuicao || {}, total)}
      </div>` : localState === 'error'
      ? '<p class="review-notice">Não foi possível carregar as avaliações do site. <button type="button" class="review-retry" data-retry-local>Tentar novamente</button></p>'
      : '<p class="review-notice">Carregando avaliações do site...</p>';

    let googleSummary = '';
    const reviewUrl = safeGoogleLink(googleData?.reviewUrl);
    const mapsUrl = safeGoogleLink(googleData?.mapsUrl);
    const isPlaces = googleData?.source === 'places';
    const googleLinks = `
      <div class="google-review-links">
        ${mapsUrl ? `<a href="${escapeReviewText(mapsUrl)}" target="_blank" rel="noopener noreferrer">Ver avaliações no Google Maps</a>` : ''}
        ${reviewUrl ? `<a href="${escapeReviewText(reviewUrl)}" target="_blank" rel="noopener noreferrer">Avaliar no Google</a>` : ''}
      </div>`;
    if (googleState === 'ready' || googleState === 'more-error') {
      const gMedia = Number(googleData?.media) || 0;
      const gTotal = Number(googleData?.total) || 0;
      googleSummary = `
        <div class="google-review-summary">
          <div class="review-summary-label">${isPlaces ? '<span class="places-attribution" translate="no">Google Maps</span>' : 'Google'} · ${escapeReviewText(googleData?.companyName || 'Empresa')}</div>
          <div class="google-review-score">
            <strong>${gTotal ? scoreLabel(gMedia) : 'Sem notas'}</strong>
            ${gTotal ? starsHTML(Math.round(gMedia)) : ''}
            <span>${countLabel(gTotal)}</span>
          </div>
          ${isPlaces ? '<p class="review-notice">Até 5 avaliações selecionadas por relevância pelo Google.</p>' : ''}
          ${isPlaces && Array.isArray(googleData.attributions) ? googleData.attributions.map((item) => {
            const link = safeAttributionLink(item.url);
            const name = escapeReviewText(item.name);
            return name ? `<span class="review-notice">${link ? `<a href="${escapeReviewText(link)}" target="_blank" rel="noopener noreferrer">${name}</a>` : name}</span>` : '';
          }).join(' · ') : ''}
          ${googleLinks}
        </div>`;
    } else if (googleState === 'link-only' || googleState === 'limited') {
      googleSummary = `<div class="google-review-summary">
        <div class="review-summary-label"><span class="places-attribution" translate="no">Google Maps</span> · ${escapeReviewText(googleData?.companyName || 'Empresa')}</div>
        <p class="review-notice">${googleState === 'limited' ? 'O limite mensal de consultas foi atingido.' : 'Consulte as avaliações no Google Maps.'}</p>
        ${googleLinks}
      </div>`;
    } else if (googleState === 'error') {
      googleSummary = `<p class="review-notice">Avaliações do Google indisponíveis no momento. <button type="button" class="review-retry" data-retry-google>Tentar novamente</button></p>${isPlaces ? googleLinks : ''}`;
    }
    if (inline) {
      if (!googleSummary) googleSummary = `<p class="review-notice">${googleState === 'loading' ? 'Carregando avaliações do Google...' : 'Este imóvel ainda não tem um perfil do Google vinculado.'}</p>`;
      summary.innerHTML = `<div class="review-overview review-overview-site"><p class="review-panel-tag">NO SITE · IMÓVEL</p>${localSummary}</div>
        <div class="review-overview review-overview-google"><p class="review-panel-tag">NO GOOGLE · PERFIL VINCULADO</p>${googleSummary}<p class="review-panel-context">A nota do Google pertence ao perfil identificado acima.</p></div>`;
    } else {
      summary.innerHTML = localSummary + googleSummary;
    }

    const entries = [
      ...(Array.isArray(localData?.avaliacoes) ? localData.avaliacoes : [])
        .map((av) => ({ av, origin: 'site', source: 'Site · ' + imovelName })),
      ...googleReviews.map((av) => ({ av, origin: 'google', isPlaces, source: isPlaces ? 'Google Maps' : 'Google · ' + (googleData?.companyName || 'Empresa') })),
    ].filter((entry) => !inline || entry.origin === selectedSource)
      .sort((a, b) => (Date.parse(b.av.data) || 0) - (Date.parse(a.av.data) || 0));
    list.innerHTML = entries.length
      ? entries.map(({ av, source, isPlaces }) => reviewItemHTML(av, source, isPlaces)).join('')
      : ((inline ? (selectedSource === 'site' ? localState : googleState) === 'loading' : localState === 'loading' || googleState === 'loading')
        ? '<p class="review-empty">Carregando avaliações...</p>'
        : '<p class="review-empty">Nenhuma avaliação disponível nesta seleção. Consulte o painel acima para mais informações.</p>');
    controls.innerHTML = (!inline || selectedSource === 'google') && googleData?.nextPageToken && (googleState === 'ready' || googleState === 'more-error')
      ? `<button type="button" class="btn btn-secondary" data-more-google ${loadingMore ? 'disabled' : ''}>${loadingMore ? 'Carregando...' : 'Carregar mais avaliações do Google'}</button>
        ${googleState === 'more-error' ? '<p class="review-notice">Não foi possível carregar mais avaliações.</p>' : ''}`
      : '';
  }

  async function loadLocalReviews() {
    const version = loadVersion;
    localState = 'loading';
    render();
    try {
      const res = await fetch(`/api/empresas/${encodeURIComponent(companyId)}/avaliacoes`);
      if (!res.ok) throw new Error('Avaliações locais indisponíveis');
      const data = await res.json();
      if (!data || !Array.isArray(data.avaliacoes)) throw new Error('Resposta de avaliações inválida');
      if (version !== loadVersion) return;
      localData = data;
      localState = 'ready';
    } catch {
      if (version !== loadVersion) return;
      localState = 'error';
    }
    render();
  }

  async function loadGoogleReviews(pageToken = '') {
    if (loadingMore) return;
    const version = loadVersion;
    loadingMore = true;
    if (!pageToken) googleState = 'loading';
    render();
    try {
      const query = pageToken ? `?pagina=${encodeURIComponent(pageToken)}` : '';
      const res = await fetch(`/api/empresas/${encodeURIComponent(companyId)}/avaliacoes-google${query}`);
      const data = await res.json();
      if (version !== loadVersion) return;
      if (!res.ok && data.source === 'places' && data.enabled) {
        googleData = data;
        googleReviews = [];
        googleState = data.limited ? 'limited' : 'error';
        return;
      }
      if (!res.ok) throw new Error('Avaliações Google indisponíveis');
      if (!data.enabled) {
        googleState = 'disabled';
        googleData = null;
        googleReviews = [];
      } else if (data.source === 'places' && !data.available) {
        googleData = data;
        googleReviews = [];
        googleState = 'link-only';
      } else if (data.available) {
        googleData = data;
        const combined = pageToken ? [...googleReviews, ...(data.avaliacoes || [])] : (data.avaliacoes || []);
        const seen = new Set();
        googleReviews = combined.filter((review) => {
          if (!review.id) return true;
          if (seen.has(review.id)) return false;
          seen.add(review.id);
          return true;
        });
        googleState = 'ready';
      } else {
        throw new Error('Avaliações Google indisponíveis');
      }
    } catch {
      if (version !== loadVersion) return;
      googleState = pageToken ? 'more-error' : 'error';
    } finally {
      if (version === loadVersion) {
        loadingMore = false;
        render();
      }
    }
  }

  modal.body.addEventListener('click', (event) => {
    const target = event.target.closest('button');
    if (!target) return;
    if (target.dataset.reviewSource) {
      selectedSource = target.dataset.reviewSource;
      modal.body.querySelectorAll('[data-review-source]').forEach((button) => {
        button.setAttribute('aria-pressed', String(button.dataset.reviewSource === selectedSource));
      });
      render();
    }
    if (target.hasAttribute('data-retry-local')) loadLocalReviews();
    if (target.hasAttribute('data-retry-google')) loadGoogleReviews();
    if (target.hasAttribute('data-more-google') && googleData?.nextPageToken) {
      loadGoogleReviews(googleData.nextPageToken);
    }
  });

  const starsContainer = find('newRatingStars');
  const buttons = [...starsContainer.querySelectorAll('.star-btn')];
  function paintStars(value) {
    buttons.forEach((button, i) => {
      button.classList.toggle('filled', i < value);
      button.innerHTML = i < value ? starFilled : starEmpty;
      button.setAttribute('aria-pressed', String(i < selectedRating));
    });
  }
  buttons.forEach((button) => {
    button.addEventListener('click', () => {
      selectedRating = Number(button.dataset.value);
      find('notaInput').value = selectedRating;
      paintStars(selectedRating);
    });
    button.addEventListener('mouseenter', () => paintStars(Number(button.dataset.value)));
  });
  starsContainer.addEventListener('mouseleave', () => paintStars(selectedRating));

  find('reviewForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const form = event.target;
    const nome = form.elements.namedItem('nome').value.trim();
    const nota = Number(form.elements.namedItem('nota').value);
    const comentario = form.elements.namedItem('comentario').value.trim();
    const status = find('reviewFormStatus');
    status.textContent = '';
    if (!nome || !nota) {
      status.textContent = 'Escolha uma nota e informe seu nome.';
      return;
    }
    const button = form.querySelector('button[type="submit"]');
    button.disabled = true;
    button.textContent = 'Enviando...';
    try {
      const res = await fetch(`/api/empresas/${encodeURIComponent(companyId)}/avaliacoes`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ nome, nota, comentario }),
      });
      if (!res.ok) throw new Error('Erro ao enviar');
      form.reset();
      selectedRating = 0;
      paintStars(0);
      find('notaInput').value = '';
      status.textContent = 'Avaliação enviada com sucesso.';
      await loadLocalReviews();
    } catch {
      status.textContent = 'Não foi possível enviar a avaliação. Tente novamente.';
    } finally {
      button.disabled = false;
      button.textContent = 'Enviar avaliação';
    }
  });

  render();
  loadLocalReviews();
  if (/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(companyId)) {
    loadGoogleReviews();
  } else {
    googleState = 'disabled';
    render();
  }
}
