const TILE_SIZE = 256;
const MIN_ZOOM = 12;
const MAX_ZOOM = 19;

function mapPixels(latitude, longitude, zoom) {
  const lat = Math.max(-85.05112878, Math.min(85.05112878, latitude));
  const sin = Math.sin(lat * Math.PI / 180);
  const size = TILE_SIZE * 2 ** zoom;
  return {
    x: (longitude + 180) / 360 * size,
    y: (0.5 - Math.log((1 + sin) / (1 - sin)) / (4 * Math.PI)) * size,
  };
}

// Renderiza os tiles no próprio documento. Em alguns navegadores no modo
// celular, o viewport de um iframe externo recebe metade do tamanho real.
export function renderPropertyMap(frame, latitude, longitude) {
  frame.innerHTML = `<div class="detail-map-tiles" aria-hidden="true"></div>
    <span class="detail-map-pin" role="img" aria-label="Localização do imóvel">
      <svg viewBox="0 0 30 40" aria-hidden="true"><path d="M15 1C7.3 1 1 7.3 1 15c0 10.2 14 24 14 24s14-13.8 14-24C29 7.3 22.7 1 15 1Z" fill="#dc4437" stroke="#a92822" stroke-width="1.5"/><circle cx="15" cy="15" r="5.5" fill="#a92822"/></svg>
    </span>
    <div class="detail-map-controls" aria-label="Zoom do mapa">
      <button type="button" data-map-zoom="in" aria-label="Aproximar mapa">+</button>
      <button type="button" data-map-zoom="out" aria-label="Afastar mapa">−</button>
    </div>
    <a class="detail-map-attribution" href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener noreferrer">© OpenStreetMap contributors</a>`;

  const layer = frame.querySelector('.detail-map-tiles');
  const zoomIn = frame.querySelector('[data-map-zoom="in"]');
  const zoomOut = frame.querySelector('[data-map-zoom="out"]');
  const tiles = new Map();
  let zoom = 16;

  const draw = () => {
    const width = frame.clientWidth;
    const height = frame.clientHeight;
    if (!width || !height) return;
    const center = mapPixels(latitude, longitude, zoom);
    const scale = 2 ** zoom;
    const left = Math.floor((center.x - width / 2) / TILE_SIZE);
    const right = Math.floor((center.x + width / 2) / TILE_SIZE);
    const top = Math.floor((center.y - height / 2) / TILE_SIZE);
    const bottom = Math.floor((center.y + height / 2) / TILE_SIZE);
    const visible = new Set();

    for (let y = Math.max(0, top); y <= Math.min(scale - 1, bottom); y++) {
      for (let x = left; x <= right; x++) {
        const wrappedX = ((x % scale) + scale) % scale;
        const key = `${zoom}/${wrappedX}/${y}`;
        visible.add(key);
        let tile = tiles.get(key);
        if (!tile) {
          tile = document.createElement('img');
          tile.className = 'detail-map-tile';
          tile.alt = '';
          tile.draggable = false;
          tile.decoding = 'async';
          tile.src = `https://tile.openstreetmap.org/${key}.png`;
          layer.appendChild(tile);
          tiles.set(key, tile);
        }
        tile.style.transform = `translate(${Math.round(x * TILE_SIZE - center.x + width / 2)}px, ${Math.round(y * TILE_SIZE - center.y + height / 2)}px)`;
      }
    }
    for (const [key, tile] of tiles) {
      if (!visible.has(key)) {
        tile.remove();
        tiles.delete(key);
      }
    }
    zoomIn.disabled = zoom === MAX_ZOOM;
    zoomOut.disabled = zoom === MIN_ZOOM;
  };

  zoomIn.addEventListener('click', () => { zoom = Math.min(MAX_ZOOM, zoom + 1); draw(); });
  zoomOut.addEventListener('click', () => { zoom = Math.max(MIN_ZOOM, zoom - 1); draw(); });
  const resizeObserver = 'ResizeObserver' in window ? new window.ResizeObserver(draw) : null;
  resizeObserver?.observe(frame);
  draw();
  return () => resizeObserver?.disconnect();
}
