# Site — apartamentos em Ubatuba

## Vínculo por nome fantasia

O endereço do site pode terminar com o valor de `empresas.nome_fantasia`.
Por exemplo, para `Recanto Ubatuba`, use `/Recanto%20Ubatuba` ou
`/recantoubatuba`. A busca ignora diferenças entre maiúsculas e minúsculas.
O link curto também remove espaços, acentos e pontuação.

Se o nome coincidir com uma rota reservada, use
`/?nome_fantasia=Recanto%20Ubatuba`. Nomes duplicados precisam ser
diferenciados no cadastro para evitar vínculo com a empresa errada.
Links antigos por WhatsApp continuam disponíveis. O WhatsApp cadastrado
segue sendo usado para contato e envio da solicitação de reserva.

## Pontos de interesse no detalhe do imóvel

O botão **Ver pontos de interesse** consulta o PostgreSQL do próprio site e mostra os lugares em até 5 km em linha reta a partir das coordenadas internas do imóvel, ordenados do mais próximo ao mais distante. Não há chamada a serviços de mapas em cada abertura, chave de API, faturamento por consulta ou limite de aberturas no código. A busca combina os pontos cadastrados com o catálogo regional do OpenStreetMap, elimina duplicatas próximas e oferece filtros por categoria.

Após a conexão com o banco, o servidor cria a tabela `osm_pontos_interesse` e inicia uma sincronização em segundo plano. Se houver dados locais com menos de sete dias, ele os reutiliza. Caso contrário, faz uma consulta regional ao Overpass e substitui o catálogo numa transação. Se a atualização falhar, o catálogo anterior continua disponível e o servidor tenta novamente no dia seguinte. O servidor precisa acessar o Overpass apenas durante a sincronização; o serviço público pode atrasar ou recusar essa atualização. A primeira sincronização pode levar alguns minutos. Os dados do OpenStreetMap podem não incluir todos os lugares existentes.

As categorias incluem praias, cachoeiras, mercados, lojas, restaurantes, cafés, farmácias, parques e atrações. A fonte é [OpenStreetMap, sob ODbL](https://www.openstreetmap.org/copyright); a atribuição aparece no popup. Para endereços ocultos, a resposta omite as coordenadas do imóvel e a distância de cada lugar, mas mantém a ordenação por proximidade. Sem coordenadas internas válidas, a busca informa que a localização deve ser cadastrada. A resposta não pode ser armazenada em cache público.

O mapa incorporado do imóvel usa OpenStreetMap. O link para traçar a rota até o imóvel usa uma URL do Google Maps sem chave de API. Cada ponto importado oferece um link para abrir sua coordenada no Google Maps; esse link não usa a API paga do Google Places.

## Avaliações do Google

A seção **Avaliações**, após a lista de imóveis, tem um seletor de imóvel,
dois painéis de notas e botões para alternar os comentários do site e do Google.
O formulário **Escrever uma avaliação neste imóvel** fica recolhido até ser aberto.
As avaliações locais continuam vinculadas ao imóvel; a nota do Google pertence
ao perfil identificado no painel. As médias são exibidas separadamente.

O botão **Avaliações** no detalhe seleciona o imóvel nessa seção. Links exclusivos
de imóveis continuam oferecendo a consulta e o formulário dentro de uma janela,
sem sair do link compartilhado. As consultas começam quando a seção entra em
vista e carregam apenas o imóvel selecionado.

Verificações: `npm run test:reviews` e `node scripts/verify-reviews-section.js`.

Uma avaliação enviada pelo site fica no site. A API oficial permite ler
avaliações do Google e responder como proprietário. Para publicar no Google, o
cliente precisa usar o formulário do próprio Google. Se configurado, o link
**Avaliar no Google** é oferecido como opção.

### Alternativa temporária com Google Places

O imóvel **Recanto Uba** já está associado ao perfil público na Rua Paulina
Piloto, em Perequê-Mirim, Ubatuba. O vínculo é pelo ID do imóvel, para evitar
mostrar as avaliações em outros imóveis. Essa alternativa exibe a nota e até
cinco avaliações selecionadas pelo Google. A publicação no site permanece
separada da publicação no Google.

Sem uma chave, o site mostra apenas os links para o Google. Para exibir as
avaliações na página, o projeto precisa ter **Places API (New)** habilitada,
faturamento vinculado e uma chave de API. O projeto pode gerar cobranças.
Consulte os [preços e franquias do Google Maps](https://developers.google.com/maps/billing-and-pricing/pricing).
O campo `reviews` usa a categoria Place Details Enterprise + Atmosphere. A
franquia publicada é de 1.000 consultas mensais por SKU e conta de faturamento.
Outros projetos na mesma conta podem consumir essa franquia.

1. Se decidir ativar o recurso, habilite o faturamento no projeto Google Cloud.
   Crie uma chave em **APIs e serviços > Credenciais** e restrinja-a à
   **Places API (New)**. Se o servidor tiver IP de saída fixo, aplique também
   a restrição por IP.
2. Para desenvolvimento local, execute `npm run google:places:configurar`
   no PowerShell, na pasta do projeto. O comando pede a chave sem exibi-la e
   a salva em `server/.env`. Não envie a chave por chat nem a inclua no Git.
   Em produção, configure `GOOGLE_PLACES_API_KEY` nas variáveis do servidor,
   por exemplo no EasyPanel, e reinicie o serviço.
3. O servidor limita por padrão suas próprias consultas a 800 por mês,
   contando também falhas. Ajuste `GOOGLE_PLACES_MONTHLY_LIMIT` entre 1 e
   1.000, se necessário. Esse limite local não controla outros projetos ou
   APIs e não garante ausência de cobranças.

Para vincular outros imóveis, informe `GOOGLE_PLACES_PROFILES` como JSON
com o ID UUID do imóvel, o `placeId` e o nome do perfil público. Os valores
substituem associações de mesmo ID do arquivo `server/google_places_profiles.json`.
Quando o vínculo OAuth tiver o mesmo `placeId` do imóvel, o Perfil da Empresa
terá prioridade automaticamente. A associação pelo ID evita mostrar avaliações
de outra empresa. Places será usado quando não houver correspondência.

### Ativação da API do Perfil da Empresa

1. Crie ou selecione um projeto no [Google Cloud](https://console.cloud.google.com/).
   Solicite acesso às [APIs do Perfil da Empresa](https://developers.google.com/my-business/content/prereqs#request-access).
   O Google exige um perfil verificado e ativo há pelo menos 60 dias para a
   solicitação, além do site da empresa. A aprovação é feita pelo Google.
2. Após a aprovação, habilite **Google My Business API**, **My Business Account
   Management API** e **My Business Business Information API** no projeto.
   Configure a tela de consentimento OAuth e crie uma credencial OAuth do tipo
   **Aplicativo para computador** ou **Aplicativo da Web**. Baixe o JSON para
   fora do repositório. Para o cliente Web, inclua
   `http://127.0.0.1:8765/oauth/callback` em **URIs de redirecionamento autorizados**
   no Google Cloud antes de executar o assistente local.
3. Na pasta do projeto, execute no PowerShell

   ```powershell
   npm run setup:google
   ```

   O comando procura em Downloads o JSON do projeto `ubnbeach`, ignorando o
   cliente anterior enquanto a autorização ainda não foi concluída. Para outro
   local, informe o caminho explicitamente com
   `npm run setup:google -- "C:\caminho\client_secret.json"`.

   Abra o endereço exibido e autorize com uma conta que gerencie os perfis
   desejados. O assistente consulta as empresas no banco, pede a seleção da
   empresa e do perfil Google e salva a configuração em `server/.env`.
   Os tokens não são exibidos. Não compartilhe o JSON ou o arquivo `.env`.
   Para vincular outra empresa, execute novamente com a mesma conta Google.
   Se o aplicativo
   OAuth externo estiver em modo de teste, o Google pode expirar o token em
   sete dias. Configure a publicação e a verificação exigidas pelo Google antes
   de usar em produção.
4. Para produção, copie os valores Google do arquivo local para as variáveis do
   servidor, por exemplo no EasyPanel
   `GOOGLE_BUSINESS_CLIENT_ID`, `GOOGLE_BUSINESS_CLIENT_SECRET`,
   `GOOGLE_BUSINESS_REFRESH_TOKEN` e `GOOGLE_BUSINESS_PROFILES`. O último
   contém o vínculo criado pelo assistente. O formato é o seguinte

   ```json
   {
     "11111111-1111-1111-1111-111111111111": {
       "accountId": "123456789",
       "locationId": "987654321",
         "placeId": "ChIJEXEMPLO",
       "reviewUrl": "https://g.page/r/EXEMPLO/review",
       "mapsUrl": "https://www.google.com/maps/place/EXEMPLO"
     }
   }
   ```

   Os links são opcionais. A conta
   autorizada precisa gerenciar os perfis associados. Cadastre apenas perfis
   cuja gestão foi autorizada pelos respectivos responsáveis.
5. Reinicie o servidor. Ao abrir **Avaliar**, os comentários do Google são
   consultados automaticamente. Se o Google estiver indisponível, a avaliação
   do site continua funcionando.

A [API do Perfil da Empresa](https://developers.google.com/my-business/content/pricing)
não cobra pelo uso para usuários registrados, sujeita a aprovação e cotas.
Custos de hospedagem e outros serviços existentes continuam aplicáveis.
As avaliações Google são mantidas apenas em cache temporário de um minuto
para reduzir consultas, sem gravação no banco. Consulte as
[políticas do Google](https://developers.google.com/my-business/content/policies).
