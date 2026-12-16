const RESERVED = new Set(['detalhes', 'api', 'assets']);

function baseSlug(name) {
  return String(name ?? '')
    .normalize('NFD').replace(/[\u0300-\u036f]/g, '')
    .toLowerCase().replace(/[^a-z0-9]+/g, '');
}

// Os nomes iguais recebem um sufixo derivado do ID, independente da ordem da API.
export function propertySlugs(apartments) {
  const groups = new Map();
  for (const apartment of apartments) {
    const normalized = baseSlug(apartment.name) || 'imovel';
    const base = /^\d{10,15}$/.test(normalized) ? `imovel${normalized}` : normalized;
    if (!groups.has(base)) groups.set(base, []);
    groups.get(base).push(apartment);
  }
  const result = new Map();
  const used = new Set(RESERVED);
  for (const base of [...groups.keys()].sort()) {
    const entries = groups.get(base).sort((a, b) => String(a.id).localeCompare(String(b.id)));
    for (const apartment of entries) {
      const suffix = entries.length > 1 || RESERVED.has(base)
        ? `-${String(apartment.id).toLowerCase().replace(/[^a-z0-9]/g, '')}` : '';
      let slug = `${base}${suffix}`;
      let number = 2;
      while (used.has(slug)) slug = `${base}${suffix}-${number++}`;
      used.add(slug);
      result.set(String(apartment.id), slug);
    }
  }
  return result;
}

export function sharedPropertySlug() {
  const parts = window.location.pathname.split('/').filter(Boolean);
  if (parts.length !== 1 || !/^[a-z0-9][a-z0-9-]*$/.test(parts[0])) return null;
  if (RESERVED.has(parts[0]) || /^\d{10,15}$/.test(parts[0])) return null;
  return parts[0];
}

export function propertyLink(apartment, apartments) {
  const slug = propertySlugs(apartments).get(String(apartment.id));
  return slug ? `${window.location.origin}/${slug}` : '';
}
