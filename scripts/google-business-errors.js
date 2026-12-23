const services = {
  'mybusinessaccountmanagement.googleapis.com': 'My Business Account Management API',
  'mybusinessbusinessinformation.googleapis.com': 'My Business Business Information API',
  'mybusiness.googleapis.com': 'Google My Business API',
};

function googleApiError(status, body, hostname) {
  const service = services[hostname] || 'API do Perfil da Empresa';
  const error = body && typeof body.error === 'object' ? body.error : {};
  const reasons = new Set([
    ...(Array.isArray(error.details) ? error.details.map(item => item?.reason) : []),
    ...(Array.isArray(error.errors) ? error.errors.map(item => item?.reason) : []),
    error.status,
  ].filter(value => typeof value === 'string').map(value => value.toLowerCase()));
  const has = (...values) => values.some(value => reasons.has(value));
  const prefix = `${service} (HTTP ${status})`;
  if (has('service_disabled', 'servicedisabled', 'accessnotconfigured', 'api_disabled')) {
    return new Error(`${prefix}: API desativada. Habilite-a no projeto Google Cloud e confira a aprovação de acesso ao Perfil da Empresa.`);
  }
  if (has('access_token_scope_insufficient', 'insufficientpermissions', 'insufficient_scope')) {
    return new Error(`${prefix}: a autorização não inclui a permissão do Perfil da Empresa. Autorize novamente com a conta responsável.`);
  }
  if (status === 429 || has('resource_exhausted', 'quota_exceeded', 'ratelimitexceeded', 'userratelimitexceeded')) {
    return new Error(`${prefix}: cota esgotada ou indisponível. Confira a cota e a aprovação do projeto no Google Cloud.`);
  }
  if (status === 403) {
    return new Error(`${prefix}: acesso negado. Confira se a API está habilitada, se o projeto tem acesso aprovado ao Perfil da Empresa e se a conta gerencia o perfil.`);
  }
  if (status === 401) return new Error(`${prefix}: autorização inválida. Execute a configuração novamente.`);
  return new Error(`${prefix}: falha na consulta ao Google.`);
}

module.exports = { googleApiError };
