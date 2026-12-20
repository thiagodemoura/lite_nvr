import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'

export type Language = 'pt' | 'en'

const english: Record<string, string> = {
  'Câmeras': 'Cameras',
  'Procurar': 'Discover',
  'Gerenciar': 'Manage',
  'Backup e sistema': 'Backup & system',
  'Alarme': 'Alarm',
  'Armar (fora)': 'Arm away',
  'Armar (em casa)': 'Arm home',
  'Desarmar': 'Disarm',
  'Sem conexão com o LiteNVR. Tentando de novo…': 'LiteNVR is offline. Retrying…',
  'Desarmado': 'Disarmed',
  'Armado (fora)': 'Armed away',
  'Armado (em casa)': 'Armed home',
  'DISPARADO': 'TRIGGERED',
  'Idioma': 'Language',
  'Ligada': 'Enabled',
  'Gravação': 'Recording',
  'Detecção': 'Detection',
  'Alertas': 'Alerts',
  'Clique para desligar': 'Click to disable',
  'Clique para ligar': 'Click to enable',
  'Sem conexão': 'Offline',
  'Câmera desligada': 'Camera disabled',
  'MOVIMENTO': 'MOTION',
  'sem gravação': 'not recording',
  'último movimento {time}': 'last motion {time}',
  'Tirar foto': 'Take snapshot',
  'Gravações e eventos': 'Recordings & events',
  'Editar': 'Edit',
  'Remover': 'Remove',
  'Nenhuma câmera cadastrada ainda.': 'No cameras have been added yet.',
  'Procurar câmeras na rede': 'Discover cameras on the network',
  'Remover esta câmera da lista? As gravações continuam no disco.': 'Remove this camera from the list? Recordings will remain on disk.',
  'Remover a câmera "{title}"? As gravações continuam no disco.': 'Remove camera "{title}"? Recordings will remain on disk.',
  'Procurar câmeras': 'Discover cameras',
  'Procurar na rede': 'Discover on network',
  'Sub-rede': 'Subnet',
  'ou': 'or',
  'IP da câmera': 'Camera IP',
  'Configurar': 'Configure',
  'Procura câmeras ONVIF e aparelhos com a porta RTSP (554) aberta. Leva até 30 s.': 'Searches for ONVIF cameras and devices with RTSP port 554 open. This may take up to 30 seconds.',
  'Nada encontrado em {subnet}. No Kubernetes, a busca ONVIF (multicast) só funciona com hostNetwork; a varredura da porta 554 funciona se o pod alcança a rede de casa. Você também pode informar o IP direto.': 'Nothing found on {subnet}. In Kubernetes, ONVIF multicast discovery requires hostNetwork; port 554 scanning works if the pod can reach your camera network. You can also enter an IP directly.',
  'Detalhes': 'Details',
  'porta {ports}': 'port {ports}',
  'já cadastrada como “{name}”': 'already configured as “{name}”',
  'Acessar {device}': 'Connect to {device}',
  'Usuário': 'Username',
  'Senha / chave de acesso': 'Password / access key',
  'Endereço ONVIF (opcional)': 'ONVIF address (optional)',
  'Buscar fluxos': 'Find streams',
  'Nas câmeras Intelbras Mibo, use admin e a chave de acesso (no app ou na etiqueta da câmera).': 'For Intelbras Mibo cameras, use admin and the access key (in the app or on the camera label).',
  'ONVIF respondeu: {details}. {count} fluxo(s). Teste para confirmar.': 'ONVIF responded: {details}. {count} stream(s). Test to confirm.',
  'ONVIF não respondeu ({error}). Abaixo, endereços comuns por fabricante: teste para ver qual funciona.': 'ONVIF did not respond ({error}). Common manufacturer URLs are listed below; test to find one that works.',
  'sem resposta': 'no response',
  'Conectando (até 15 s)…': 'Connecting (up to 15 seconds)…',
  'Funciona': 'Working',
  ' (H.265: ao vivo gasta mais CPU)': ' (H.265 uses more CPU for live video)',
  'Testar': 'Test',
  'principal': 'main stream',
  'secundário': 'substream',
  'Outra URL': 'Other URL',
  'Adicionar à lista': 'Add to list',
  'Salvar câmera': 'Save camera',
  'URL informada': 'Entered URL',
  'Câmera “{name}” salva e já conectando.': 'Camera “{name}” saved and connecting.',
  'Ver câmeras': 'View cameras',
  '· ou procure a próxima acima.': '· or discover another camera above.',
  'A gravação segue o padrão do servidor (desligada, a menos que ele tenha sido iniciado com -record). Dá para ligar por câmera na tela inicial ou no Home Assistant.': 'Recording follows the server default (off unless it was started with -record). You can enable it per camera on the home screen or in Home Assistant.',
  'Carregando…': 'Loading…',
  'Nada neste dia.': 'Nothing on this day.',
  'gravação desligada': 'recording disabled',
  'Gravações': 'Recordings',
  'Eventos': 'Events',
  'Fotos': 'Snapshots',
  'Baixar este trecho': 'Download this clip',
  'movimento': 'motion',
  'sem análise': 'not analyzed',
  'gravando…': 'recording…',
  'foto': 'snapshot',
  'Sem gravação nesse horário': 'No recording at this time',
  'Escolha um item na lista': 'Select an item from the list',
  '{minutes} min {seconds} s': '{minutes} min {seconds} sec',
  '{seconds} s': '{seconds} sec',
  'Gerenciar câmeras': 'Manage cameras',
  'Cancelar': 'Cancel',
  'Adicionar manualmente': 'Add manually',
  'Nova câmera': 'New camera',
  'Nenhuma câmera cadastrada.': 'No cameras registered.',
  'Câmera': 'Camera',
  'Endereço': 'Address',
  'Pasta': 'Folder',
  '● conectada': '● online',
  '● sem conexão': '● offline',
  'arquivo de config.': 'config file',
  '· senha salva': '· password saved',
  'ligada': 'enabled',
  'desligada': 'disabled',
  'só movimento': 'motion only',
  'sempre': 'always',
  'edite no arquivo': 'edit in config file',
  'As câmeras ficam salvas no banco SQLite. Ligar/desligar gravação, detecção e alertas fica na tela de câmeras ou no Home Assistant, e é lembrado após reiniciar.': 'Cameras are saved in the SQLite database. Recording, detection, and alerts can be toggled on the camera screen or in Home Assistant, and are remembered after restart.',
  'Editar câmera': 'Edit camera',
  'Esta câmera vem do arquivo de configuração e só pode ser alterada lá.': 'This camera comes from the configuration file and can only be changed there.',
  'Salvar alterações': 'Save changes',
  'Salvar reconecta a câmera. Gravações já feitas continuam na pasta antiga.': 'Saving reconnects the camera. Existing recordings remain in the previous folder.',
  'Fazer backup': 'Create backup',
  'Salva as câmeras (endereço, usuário, controles, pasta) e as configurações do banco.': 'Saves cameras (address, username, controls, folder) and database settings.',
  'incluir senhas das câmeras': 'include camera passwords',
  'O arquivo terá as senhas em texto puro. Guarde-o em lugar seguro.': 'The file will contain passwords in plain text. Store it somewhere safe.',
  'Baixar backup (.json)': 'Download backup (.json)',
  'Baixar cópia do banco (.db)': 'Download database copy (.db)',
  'Restaurar': 'Restore',
  'Modo': 'Mode',
  'Juntar (cria e atualiza)': 'Merge (create and update)',
  'Substituir (remove as que não estão no backup)': 'Replace (remove cameras not in backup)',
  'Substituir: câmeras criadas pela tela que não estão no backup serão removidas. Continuar?': 'Replace: cameras added through the UI that are not in the backup will be removed. Continue?',
  'Arquivo inválido: {error}': 'Invalid file: {error}',
  'não é um backup do LiteNVR': 'this is not a LiteNVR backup',
  'Restaurado: {created} criada(s), {updated} atualizada(s), {removed} removida(s), {skipped} ignorada(s).': 'Restored: {created} created, {updated} updated, {removed} removed, {skipped} skipped.',
  '{name}: {count} câmera(s), exportado em {date}.': '{name}: {count} camera(s), exported on {date}.',
  'Inclui senhas.': 'Includes passwords.',
  'Sem senhas: câmeras existentes mantêm a senha atual; câmeras novas ficarão sem senha.': 'No passwords: existing cameras keep their current password; new cameras will have no password.',
  'Câmeras que vêm do arquivo de configuração não são alteradas pela restauração.': 'Cameras from the configuration file are not changed by restore.',
  'Sistema': 'System',
  'Versão': 'Version',
  'Banco de dados': 'Database',
  'Dados (fotos, eventos)': 'Data (snapshots, events)',
  'Câmeras novas': 'New cameras',
  'começam gravando (-record)': 'start recording (-record)',
  'começam sem gravar': 'start without recording',
  'Retenção': 'Retention',
  'dias': 'days',
  ' · limite {size} GB': ' · limit {size} GB',
  'configurado': 'configured',
  'Home Assistant (MQTT)': 'Home Assistant (MQTT)',
  'A pasta geral das gravações muda com -recordings, LITENVR_RECORDINGS ou recordings_dir na configuração. Cada câmera pode ter a sua em Gerenciar.': 'The global recordings folder is set by -recordings, LITENVR_RECORDINGS, or recordings_dir in the configuration. Each camera can have its own folder in Manage.',
  'Nome exibido': 'Display name',
  'Identificador': 'Identifier',
  '(a-z, 0-9, - e _)': '(a-z, 0-9, - and _)',
  '(não muda)': '(cannot be changed)',
  'Quando gravar': 'Recording mode',
  'Só com movimento': 'On motion only',
  'Sempre': 'Always',
  'Fluxo principal (gravação)': 'Main stream (recording)',
  'Fluxo secundário (ao vivo e movimento; vazio = usa o principal)': 'Substream (live and motion; blank = use main stream)',
  'Para testar, digite a senha (a salva não é enviada à tela).': 'Enter the password to test (the saved password is not sent to the browser).',
  '•••••• (deixe vazio para manter)': '•••••• (leave blank to keep current password)',
  'Pasta das gravações (opcional)': 'Recordings folder (optional)',
  'Ajustes avançados': 'Advanced settings',
  'Sensibilidade: % da imagem que precisa mudar': 'Sensitivity: percentage of image that must change',
  'Segundos sem movimento para encerrar o evento': 'Seconds without motion before ending an event',
  'Margem antes / depois (s)': 'Pre / post-event buffer (s)',
  'Ao vivo: quadros por segundo / largura': 'Live: frames per second / width',
  'Gravar áudio (converte para AAC, usa mais CPU)': 'Record audio (converts to AAC and uses more CPU)',
}

interface I18nValue {
  language: Language
  setLanguage: (language: Language) => void
  t: (text: string, values?: Record<string, string | number>) => string
  locale: string
}

const I18nContext = createContext<I18nValue | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [language, setLanguageState] = useState<Language>(() =>
    localStorage.getItem('litenvr-language') === 'en' ? 'en' : 'pt',
  )

  const setLanguage = (next: Language) => {
    localStorage.setItem('litenvr-language', next)
    setLanguageState(next)
  }

  useEffect(() => {
    document.documentElement.lang = language === 'en' ? 'en' : 'pt-BR'
  }, [language])

  const value = useMemo<I18nValue>(() => ({
    language,
    setLanguage,
    locale: language === 'en' ? 'en-US' : 'pt-BR',
    t: (text, values = {}) => {
      const translated = language === 'en' ? (english[text] ?? text) : text
      return translated.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? `{${key}}`))
    },
  }), [language])

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n() {
  const context = useContext(I18nContext)
  if (!context) throw new Error('useI18n must be used within I18nProvider')
  return context
}
