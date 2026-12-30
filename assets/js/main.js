import { SITE_CONFIG } from './config.js';
import { APARTMENTS as FALLBACK_APARTMENTS } from './apartments.js';
import { openApartmentDetail } from './detail.js';
import { propertySlugs, sharedPropertySlug } from './property-links.js';
import { showToast } from './toast.js';
import {
  ICONS,
  buildWhatsAppLink,
  guardImage,
  optimizedImageSrcSet,
  optimizedImageUrl,
  isPromoRoute,
  companyRouteSegment,
  linkedCompany,
  linkedCompanyQuery,
  normalizeWhatsAppNumber,
  setLinkedCompany,
} from './utils.js';

/* ============================================================
 *  Liga os dados de configuração ao HTML (brand e links de
 *  WhatsApp). O contato mostra apenas o telefone.
 * ============================================================ */
function bindConfig() {
  document.querySelectorAll('[data-bind="brandName"]').forEach((el) => (el.textContent = SITE_CONFIG.brandName));
  document.querySelectorAll('[data-bind="whatsappDisplay"]').forEach((el) => (el.textContent = SITE_CONFIG.whatsappDisplay));

  const hasWhatsApp = Boolean(SITE_CONFIG.whatsappNumber);
  if (hasWhatsApp) {
    const generalLink = buildWhatsAppLink(SITE_CONFIG.whatsappDefaultMessage);
    document.querySelectorAll('[data-whatsapp-general]').forEach((a) => (a.href = generalLink));
  } else {
    document.querySelectorAll('[data-whatsapp-general], [data-contact-heading], .wa-float, .cta-banner')
      .forEach((el) => el.setAttribute('hidden', ''));
  }
}

/* ============================================================
 *  Injeta os ícones estáticos declarados via [data-icon]
 * ============================================================ */
function injectIcons() {
  document.querySelectorAll('[data-icon]').forEach((el) => {
    const icon = ICONS[el.dataset.icon];
    if (icon) el.innerHTML = icon;
  });
}

/* ============================================================
 *  Cards dos apartamentos
 * ------------------------------------------------------------
 *  Os dados vêm da API do backend Go (/api/imoveis), lida
 *  direto do banco. Com /<nome-fantasia> na URL, mostra só os imóveis
 *  daquela empresa; sem
 *  vínculo (raiz do site) mostra o catálogo público de todas as
 *  empresas. Na rota /detalhes (propaganda Leantech) nada é carregado.
 *  Se a API estiver fora do ar e houver vínculo, o site cai para os
 *  dados locais de exemplo (apartments.js).
 * ============================================================ */
const API_IMOVEIS_URL = '/api/imoveis';
const API_EMPRESA_URL = '/api/empresa';
let APARTMENTS = [];
let LINK_APARTMENTS = [];
let linkIndexRequest = null;
const detailRequests = new Map();
let detailSelection = 0;

async function loadApartments() {
  if (isPromoRoute()) {
    APARTMENTS = [];
    return;
  }
  if (typeof fetch === 'undefined') {
    APARTMENTS = FALLBACK_APARTMENTS;
    return;
  }

  const companyQuery = linkedCompanyQuery();
  const params = new URLSearchParams(companyQuery);
  params.set('resumo', '1');
  linkIndexRequest = companyQuery
    ? fetch(`${API_IMOVEIS_URL}/links`).then((response) => response.ok ? response.json() : [])
      .then((links) => { LINK_APARTMENTS = Array.isArray(links) ? links : []; })
      .catch(() => { LINK_APARTMENTS = []; })
    : null;
  try {
    const response = await fetch(`${API_IMOVEIS_URL}?${params}`);
    if (!response.ok) throw new Error(`HTTP ${response.status}`);
    const data = await response.json();
    const valid = Array.isArray(data) && data.every((a) => a && a.id && a.name);
    if (!valid) throw new Error('Catálogo inválido');
    APARTMENTS = data;
    if (!companyQuery) LINK_APARTMENTS = data;
  } catch {
    APARTMENTS = companyQuery ? [] : FALLBACK_APARTMENTS;
    LINK_APARTMENTS = [];
  }
}

function fetchApartmentDetail(apartment) {
  // Dados locais de exemplo não têm IDs de banco.
  const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
  if (!uuid.test(apartment.id) || !uuid.test(apartment.empresaId)) return null;
  const key = `${apartment.empresaId}/${apartment.id}`;
  const cached = detailRequests.get(key);
  if (cached && Date.now() - cached.created < 60000) return cached.promise;
  const promise = fetch(`${API_IMOVEIS_URL}/${encodeURIComponent(apartment.id)}?empresa_id=${encodeURIComponent(apartment.empresaId)}`)
    .then(async (response) => {
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const detail = await response.json();
      if (detail?.id !== apartment.id) throw new Error('Imóvel inválido');
      return detail;
    }).catch((error) => {
      detailRequests.delete(key);
      throw error;
    });
  detailRequests.set(key, { created: Date.now(), promise });
  return promise;
}

function showApartment(apartment, button) {
  const selection = ++detailSelection;
  const open = (detail) => {
    if (selection !== detailSelection) return;
    openApartmentDetail(detail, {
      apartments: APARTMENTS,
      linkApartments: LINK_APARTMENTS,
      onSelectApartment: (selected) => showApartment(selected),
    });
  };
  const request = fetchApartmentDetail(apartment);
  if (!request && !linkIndexRequest) {
    open(apartment);
    return;
  }
  if (button) {
    button.disabled = true;
    button.setAttribute('aria-busy', 'true');
  }
  void Promise.all([request || apartment, linkIndexRequest]).then(([detail]) => open(detail))
    .catch(() => showToast('Não foi possível carregar o imóvel. Tente novamente.'))
    .finally(() => {
      if (button) {
        button.disabled = false;
        button.removeAttribute('aria-busy');
      }
    });
}

/* ============================================================
 *  Dados da empresa vinculada
 * ------------------------------------------------------------
 *  Os dados retornados por /api/empresa atualizam o SITE_CONFIG
 *  (WhatsApp, endereço, mapa) com os dados cadastrados no banco.
 *  O nome do site (brandName) é fixo e não é alterado pela empresa
 *  vinculada. Se a API estiver fora, mantém o config.js.
 * ============================================================ */
function formatWhatsAppDisplay(digits) {
  if (digits.length === 11) return `(${digits.slice(0, 2)}) ${digits.slice(2, 7)}-${digits.slice(7)}`;
  if (digits.length === 10) return `(${digits.slice(0, 2)}) ${digits.slice(2, 6)}-${digits.slice(6)}`;
  return digits;
}

function applyCompany(empresa) {
  if (empresa) {
    const number = normalizeWhatsAppNumber(empresa.whatsapp);
    SITE_CONFIG.whatsappNumber = number || '';
    SITE_CONFIG.whatsappDisplay = number ? formatWhatsAppDisplay(number.slice(2)) : '';
  }
}

function escapeAttr(value) {
  return String(value ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('"', '&quot;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;');
}

function apartmentCard(apartment, index) {
  const rawCover =
    (Array.isArray(apartment.imageDetails) && apartment.imageDetails.find((image) => image?.url)?.url) ||
    (Array.isArray(apartment.images) && apartment.images[0]) ||
    '';
  const cover = optimizedImageUrl(rawCover, 800);
  const coverSrcSet = rawCover ? optimizedImageSrcSet(rawCover) : '';

  return `
    <article class="apt-card reveal" data-delay="${(index % 3) * 100}" data-apartment="${apartment.id}">
      <button type="button" class="apt-media" data-action="details" aria-label="Ver detalhes do ${apartment.name}">
        <img src="${escapeAttr(cover)}"${coverSrcSet ? ` srcset="${escapeAttr(coverSrcSet)}" sizes="(max-width: 640px) 100vw, (max-width: 1024px) 50vw, 380px"` : ''} alt="Foto do ${apartment.name}" loading="lazy" decoding="async" fetchpriority="low" />
      </button>

      <div class="apt-body">
        <h3>${apartment.name}</h3>
        ${apartment.location ? `<p class="apt-location">${ICONS.pin}<span>${apartment.location}</span></p>` : ''}
        ${
          apartment.ratingTotal > 0
            ? `<p class="apt-rating" aria-label="Nota ${Number(apartment.ratingMedia).toFixed(1).replace('.', ',')} de 5 em ${apartment.ratingTotal} ${apartment.ratingTotal === 1 ? 'avaliação' : 'avaliações'}">${ICONS.star}<strong>${Number(apartment.ratingMedia).toFixed(1).replace('.', ',')}</strong><span>(${apartment.ratingTotal})</span></p>`
            : ''
        }
        ${
          !linkedCompany() && apartment.empresaNome
            ? `<p class="apt-empresa">${ICONS.building}<span>Anunciado por ${apartment.empresaNome}</span></p>`
            : ''
        }

        <div class="apt-foot">
          <div class="apt-price">
            <strong>${apartment.price ?? 'Sob consulta'}</strong>
          </div>
          ${
            apartment.available
              ? `<button type="button" class="btn btn-primary" data-action="details">Ver detalhes</button>`
              : `<button type="button" class="btn btn-outline" data-action="details">Ver detalhes</button>`
          }
        </div>
      </div>
    </article>`;
}

function renderApartments(filtered = null) {
  const grid = document.getElementById('apartmentsGrid');
  if (!grid || isPromoRoute()) return;

  const list = filtered ?? APARTMENTS;
  const results = document.getElementById('aptResults');
  if (results) {
    const count = `${list.length} ${list.length === 1 ? 'imóvel' : 'imóveis'}`;
    results.textContent = filtered && list.length !== APARTMENTS.length
      ? `Exibindo ${count} de ${APARTMENTS.length} imóveis`
      : `${count} disponível${list.length === 1 ? '' : 'is'}`;
  }

  if (list.length === 0) {
    grid.innerHTML = filtered
      ? '<p class="section-sub apt-empty">Nenhum imóvel encontrado com esses filtros. Ajuste a busca ou limpe os filtros.</p>'
      : '<p class="section-sub">Nenhum imóvel disponível no momento.</p>';
    return;
  }

  grid.innerHTML = list.map(apartmentCard).join('');

  // Re-render por filtro: cards novos não passam pelo observer de reveal,
  // então entram direto com a animação concluída
  if (filtered) grid.querySelectorAll('.reveal').forEach((el) => el.classList.add('in'));

  grid.querySelectorAll('img').forEach(guardImage);

  grid.querySelectorAll('.apt-card').forEach((card) => {
    card.addEventListener('click', () => {
      const apartment = APARTMENTS.find((a) => a.id === card.dataset.apartment);
      if (apartment) showApartment(apartment, card.querySelector('[data-action="details"]'));
    });
  });
}

/* ============================================================
 *  Filtros da seção de imóveis
 * ------------------------------------------------------------
 *  Nome (busca parcial), quantidade de pessoas (capacidade mínima)
 *  e local. As opções de pessoas e local são montadas a partir
 *  dos próprios imóveis carregados.
 * ============================================================ */
function trendingScore(a) {
  const media = Number(a.ratingMedia) || 0;
  const total = Number(a.ratingTotal) || 0;
  const recent = Number(a.ratingRecent) || 0;
  if (!total) return 0;
  return media * Math.log10(total + 1) + Math.min(recent, 10) * 0.4 + (a.featured ? 0.5 : 0);
}

function sortApartments(list) {
  const sort = document.getElementById('aptFilterSort')?.value ?? '';
  if (!sort) return list;

  const media = (a) => Number(a.ratingMedia) || 0;
  const total = (a) => Number(a.ratingTotal) || 0;
  const price = (a) => {
    const value = Number(a.dailyPrice);
    return Number.isFinite(value) && value > 0 ? value : null;
  };
  const byCode = (a, b) =>
    String(a.code || a.id || '').localeCompare(String(b.code || b.id || ''), 'pt-BR', { numeric: true });

  const sorted = [...list];
  if (sort === 'em-alta') {
    sorted.sort((a, b) => trendingScore(b) - trendingScore(a) || media(b) - media(a) || byCode(a, b));
  } else if (sort === 'avaliacao') {
    sorted.sort((a, b) => media(b) - media(a) || total(b) - total(a) || byCode(a, b));
  } else if (sort === 'avaliacoes') {
    sorted.sort((a, b) => total(b) - total(a) || media(b) - media(a) || byCode(a, b));
  } else if (sort === 'preco-menor') {
    sorted.sort((a, b) => {
      const pa = price(a);
      const pb = price(b);
      if (pa === null && pb === null) return byCode(a, b);
      if (pa === null) return 1;
      if (pb === null) return -1;
      return pa - pb || byCode(a, b);
    });
  } else if (sort === 'preco-maior') {
    sorted.sort((a, b) => {
      const pa = price(a);
      const pb = price(b);
      if (pa === null && pb === null) return byCode(a, b);
      if (pa === null) return 1;
      if (pb === null) return -1;
      return pb - pa || byCode(a, b);
    });
  }
  return sorted;
}

function applyApartmentFilters() {
  const name = (document.getElementById('aptFilterName')?.value ?? '').trim().toLowerCase();
  const guests = Number(document.getElementById('aptFilterGuests')?.value || 0);
  const location = document.getElementById('aptFilterLocation')?.value ?? '';

  const filtered = APARTMENTS.filter((a) => {
    if (name && !(a.name ?? '').toLowerCase().includes(name)) return false;
    if (guests && (a.capacity ?? 0) < guests) return false;
    if (location && a.location !== location) return false;
    return true;
  });
  return sortApartments(filtered);
}

function initApartmentFilters() {
  const form = document.getElementById('aptFilters');
  if (!form || isPromoRoute()) return;

  refreshApartmentFilterOptions();

  const update = () => renderApartments(applyApartmentFilters());
  form.addEventListener('input', update);
  form.addEventListener('change', update);
  form.addEventListener('reset', () => setTimeout(update));
}

function refreshApartmentFilterOptions() {
  const guestsEl = document.getElementById('aptFilterGuests');
  const locationEl = document.getElementById('aptFilterLocation');
  if (!guestsEl || !locationEl) return;

  const selectedGuests = guestsEl.value;
  const selectedLocation = locationEl.value;
  guestsEl.innerHTML = '<option value="">Todas</option>';
  locationEl.innerHTML = '<option value="">Todos</option>';

  const capacities = [...new Set(APARTMENTS.map((a) => a.capacity).filter(Number.isFinite))].sort((x, y) => x - y);
  capacities.forEach((c) => {
    const opt = document.createElement('option');
    opt.value = String(c);
    opt.textContent = `${c} ou mais`;
    guestsEl.appendChild(opt);
  });

  [...new Set(APARTMENTS.map((a) => a.location).filter(Boolean))].sort().forEach((loc) => {
    const opt = document.createElement('option');
    opt.value = loc;
    opt.textContent = loc;
    locationEl.appendChild(opt);
  });

  if (capacities.some((capacity) => String(capacity) === selectedGuests)) guestsEl.value = selectedGuests;
  if ([...locationEl.options].some((option) => option.value === selectedLocation)) locationEl.value = selectedLocation;
}

/* ============================================================
 *  Header, menu mobile e navegação
 * ============================================================ */
function initNavigation() {
  const header = document.getElementById('siteHeader');
  const toggle = document.getElementById('navToggle');
  const menu = document.getElementById('mobileMenu');

  const onScroll = () => {
    const scrolled = window.scrollY > 110;
    header.classList.toggle('is-scrolled', scrolled);
  };
  onScroll();
  window.addEventListener('scroll', onScroll, { passive: true });

  const closeMenu = () => {
    menu.classList.remove('is-open');
    toggle.classList.remove('is-active');
    toggle.setAttribute('aria-expanded', 'false');
    toggle.setAttribute('aria-label', 'Abrir menu');
    menu.setAttribute('aria-hidden', 'true');
    header.classList.remove('menu-open');
    document.body.classList.remove('no-scroll');
  };

  toggle.addEventListener('click', () => {
    const open = !menu.classList.contains('is-open');
    menu.classList.toggle('is-open', open);
    toggle.classList.toggle('is-active', open);
    toggle.setAttribute('aria-expanded', String(open));
    toggle.setAttribute('aria-label', open ? 'Fechar menu' : 'Abrir menu');
    menu.setAttribute('aria-hidden', String(!open));
    header.classList.toggle('menu-open', open);
    document.body.classList.toggle('no-scroll', open);
  });

  menu.querySelectorAll('a').forEach((a) => a.addEventListener('click', closeMenu));
  menu.querySelector('.mobile-menu-backdrop')?.addEventListener('click', closeMenu);
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && menu.classList.contains('is-open')) closeMenu();
  });

  const closeBtn = document.getElementById('mobileMenuClose');
  if (closeBtn) closeBtn.addEventListener('click', closeMenu);
}

/* ============================================================
 *  Animações de entrada durante o scroll
 * ============================================================ */
function initReveals() {
  const els = document.querySelectorAll('.reveal');
  if (!('IntersectionObserver' in window)) {
    els.forEach((el) => el.classList.add('in'));
    return;
  }

  const io = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (entry.isIntersecting) {
          entry.target.classList.add('in');
          io.unobserve(entry.target);
        }
      });
    },
    { threshold: 0.12, rootMargin: '0px 0px -40px 0px' }
  );

  els.forEach((el) => {
    if (el.dataset.delay) el.style.transitionDelay = `${el.dataset.delay}ms`;
    io.observe(el);
  });
}

/* ============================================================
 *  Título do hero: letras entram uma por vez
 * ============================================================ */
function initHeroTitle() {
  const h1 = document.querySelector('.hero h1');
  if (!h1 || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return;

  const LETTER_STEP = 8;
  let letterIndex = 0;
  h1.setAttribute('aria-label', h1.textContent.trim().replace(/\s+/g, ' '));

  const wrapLetters = (node, parent) => {
    node.textContent.split(/(\s+)/).forEach((part) => {
      if (!part) return;
      if (/^\s+$/.test(part)) {
        parent.appendChild(document.createTextNode(part));
      } else {
        const word = document.createElement('span');
        word.className = 'word';
        word.setAttribute('aria-hidden', 'true');
        Array.from(part).forEach((char) => {
          const letter = document.createElement('span');
          letter.className = 'letter';
          letter.style.setProperty('--d', `${letterIndex * LETTER_STEP}ms`);
          letter.textContent = char;
          word.appendChild(letter);
          letterIndex += 1;
        });
        parent.appendChild(word);
      }
    });
  };

  Array.from(h1.childNodes).forEach((node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const fragment = document.createDocumentFragment();
      wrapLetters(node, fragment);
      h1.replaceChild(fragment, node);
    } else if (node.nodeType === Node.ELEMENT_NODE) {
      if (node.tagName === 'BR') {
        return;
      }
      const original = Array.from(node.childNodes);
      node.textContent = '';
      original.forEach((child) => {
        if (child.nodeType === Node.TEXT_NODE) wrapLetters(child, node);
        else node.appendChild(child);
      });
    }
  });

  h1.classList.add('play');
}

/* ============================================================
 *  Animação automática do hero
 * ------------------------------------------------------------
 *  Carrega o vídeo quando o destaque fica visível e inicia a
 *  reprodução sem exigir interação do visitante.
 * ============================================================ */
function heroVideoAllowed() {
  if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return false;
  if (window.matchMedia?.('(max-width: 760px)').matches) return false;
  const connection = navigator.connection || navigator.mozConnection || navigator.webkitConnection;
  if (connection?.saveData) return false;
  if (/^(slow-2g|2g)$/.test(connection?.effectiveType || '')) return false;
  return true;
}

function initHeroVideo() {
  const video = document.querySelector('.hero-bg video');
  const source = video?.querySelector('source[data-src]');
  if (!video || !source || !heroVideoAllowed()) return;

  let started = false;
  const start = () => {
    if (started || !source.dataset.src) return;
    started = true;
    video.muted = true;
    video.defaultMuted = true;
    video.autoplay = true;
    video.loop = true;
    video.playsInline = true;
    video.preload = 'metadata';
    source.src = source.dataset.src;
    source.removeAttribute('data-src');
    video.load();

    const play = () => {
      try {
        video.play()?.catch((error) => {
          if (error?.name === 'NotAllowedError') {
            document.addEventListener('pointerdown', play, { once: true });
          }
        });
      } catch {}
    };
    video.addEventListener('canplay', play, { once: true });
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) play();
    });
    window.addEventListener('pageshow', play);
    play();
  };

  // Prioriza o HTML, a capa e as primeiras imagens dos imóveis antes do vídeo pesado.
  if ('requestIdleCallback' in window) window.requestIdleCallback(start, { timeout: 3000 });
  else window.setTimeout(start, 1200);
  window.addEventListener('pointerdown', start, { once: true, passive: true });
}
function setupPromoMode() {
  if (!isPromoRoute()) return;

  document.getElementById('apartamentos')?.setAttribute('hidden', '');
  document.getElementById('como-funciona')?.setAttribute('hidden', '');
  document.getElementById('leantechPromo')?.removeAttribute('hidden');

  // Esconde os links de navegação das seções removidas
  document
    .querySelectorAll('a[href="#apartamentos"], a[href="#como-funciona"]')
    .forEach((a) => a.setAttribute('hidden', ''));

  // Na propaganda não há para quem reservar: some os botões de
  // WhatsApp (header, menu mobile, faixa de CTA e botão flutuante).
  document.querySelectorAll('[data-whatsapp-general]').forEach((el) => el.setAttribute('hidden', ''));
  document.querySelector('.wa-float')?.setAttribute('hidden', '');
  document.querySelector('.cta-banner')?.setAttribute('hidden', '');
  document.querySelector('.site-footer')?.setAttribute('hidden', '');
}

/* ============================================================
 *  Modo catálogo (raiz do site, sem empresa vinculada)
 * ------------------------------------------------------------
 *  Sem o nome fantasia na URL, o site mostra os imóveis de todas as
 *  empresas. Como não há uma empresa única por trás da
 *  página, os botões genéricos de WhatsApp (faixa de CTA e contato
 *  do rodapé) saem de cena — o contato acontece pelo botão Alugar
 *  de cada imóvel, que abre o WhatsApp da empresa daquele imóvel.
 * ============================================================ */
function setupCatalogMode() {
  if (linkedCompany() || isPromoRoute()) return;

  document.querySelectorAll('[data-whatsapp-general]').forEach((el) => el.setAttribute('hidden', ''));
  document.querySelectorAll('[data-contact-heading]').forEach((el) => el.setAttribute('hidden', ''));
  document.querySelector('.wa-float')?.setAttribute('hidden', '');
  document.querySelector('.cta-banner')?.setAttribute('hidden', '');
}

/* ============================================================
 *  Inicialização
 * ============================================================ */
function init() {
  bindConfig();
  injectIcons();
  setupPromoMode();
  setupCatalogMode();
  const grid = document.getElementById('apartmentsGrid');
  if (grid && !isPromoRoute()) grid.innerHTML = '<p class="section-sub" role="status">Carregando imóveis...</p>';
  initApartmentFilters();
  initNavigation();
  initReveals();
  initHeroTitle();
  initHeroVideo();

  const year = document.getElementById('currentYear');
  if (year) year.textContent = String(new Date().getFullYear());
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', start);
} else {
  start();
}

async function start() {
  const segment = companyRouteSegment();
  const rootName = window.location.pathname === '/'
    ? new URLSearchParams(window.location.search).get('nome_fantasia') : null;
  const name = rootName || segment;
  if (!name) {
    startSite();
    return;
  }

  document.body.classList.add('shared-property-page');
  const status = document.createElement('main');
  status.className = 'shared-property-status';
  status.setAttribute('role', 'status');
  status.textContent = 'Carregando...';
  document.body.appendChild(status);

  try {
    let response = await fetch(`${API_EMPRESA_URL}?nome_fantasia=${encodeURIComponent(name)}`);
    // Links antigos por telefone continuam funcionando durante a transição.
    if (response.status === 404 && /^\d{10,15}$/.test(name)) {
      response = await fetch(`${API_EMPRESA_URL}?whatsapp=${encodeURIComponent(name)}`);
    }
    if (response.ok) {
      const company = await response.json();
      if (!company?.id || !company?.name) throw new Error('Empresa inválida');
      setLinkedCompany(company);
      applyCompany(company);
      status.remove();
      document.body.classList.remove('shared-property-page');
      startSite();
      return;
    }
    if (response.status === 409) {
      status.textContent = 'Há mais de uma empresa com esse nome fantasia. Confira o cadastro.';
      return;
    }
    if (response.status !== 404) throw new Error('Empresa indisponível');
    // Se o nome não for de uma empresa, verifica se é um link de imóvel.
    openSharedProperty(status);
  } catch {
    status.textContent = 'Não foi possível carregar a página. Atualize e tente novamente.';
  }
}

function openSharedProperty(status) {
  const sharedSlug = sharedPropertySlug();
  if (sharedSlug) {
    void fetch(`${API_IMOVEIS_URL}/links`)
      .then((response) => {
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        return response.json();
      })
      .then(async (apartments) => {
        if (!Array.isArray(apartments)) throw new Error('Catálogo inválido');
        const slugs = propertySlugs(apartments);
        const apartment = apartments.find((item) => slugs.get(String(item.id)) === sharedSlug);
        if (!apartment) {
          status.textContent = 'Imóvel não encontrado.';
          return;
        }
        const detail = await fetchApartmentDetail(apartment) || apartment;
        status.remove();
        document.title = `${detail.name} | UB N' BEACH`;
        openApartmentDetail(detail, { shared: true });
      })
      .catch(() => { status.textContent = 'Não foi possível carregar o imóvel. Atualize a página para tentar novamente.'; });
    return;
  }
  status.textContent = 'Empresa ou imóvel não encontrado.';
}

function startSite() {
  init();

  void loadApartments()
    .then(() => {
      refreshApartmentFilterOptions();
      renderApartments(applyApartmentFilters());
    })
    .catch(() => {});
}
