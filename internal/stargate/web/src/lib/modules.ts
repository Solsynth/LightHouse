/**
 * The module IDs Stargate reports through GET /api/modules. The console gates
 * its surfaces on these instead of guessing which backend is compiled in.
 */
export const MODULES = {
  auth: 'app.solian.id.auth',
  accounts: 'app.solian.id.accounts',
  profiles: 'app.solian.id.profiles',
  keys: 'app.solian.id.keys',
  social: 'app.solian.id.social',
  relationships: 'app.solian.id.relationships',
  tickets: 'app.solian.id.tickets',
  admin: 'app.solian.admin',
  wallet: 'app.solian.wallet',
  accountRecords: 'app.solian.id.accountrecords',
  accountEvents: 'app.solian.id.accountevents',
  progression: 'app.solian.id.progression',
  realm: 'app.solian.id.realm',
  nfc: 'app.solian.id.nfc',
  purchases: 'app.solian.id.purchases',
  rewind: 'app.solian.id.rewind',
  domainTrust: 'app.solian.id.domaintrust',
  ipCheck: 'app.solian.id.ipcheck',
  passkit: 'app.solian.id.passkit',
  e2ee: 'app.solian.e2ee',
  wellbeing: 'app.solian.id.wellbeing',
  presenceProviders: 'app.solian.id.presenceproviders',
  oidc: 'app.solian.id.oidc',
  spells: 'app.solian.id.spells',
  wellknown: 'app.solian.wellknown',
} as const
