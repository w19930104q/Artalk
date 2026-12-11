import type { LocalUser } from 'artalk'
import { defineStore } from 'pinia'
import sha256 from 'crypto-js/sha256'
import md5 from 'crypto-js/md5'
import { bootParams, getArtalk } from '../global'

interface UserState extends LocalUser {
  /**
   * Current site name
   */
  site: string
  site_ids?: number[]
  site_names?: string[]
  global_admin?: boolean
}

export const useUserStore = defineStore('user', {
  state: () =>
    <UserState>{
      site: bootParams.site || '',
      ...bootParams.user,
    },
  actions: {
    logout() {
      this.$reset()
      getArtalk()?.ctx.getUser().logout()
    },
    sync() {
      const user = getArtalk()?.ctx.getUser()
      if (!user) throw new Error('Artalk is not initialized')
      if (!user.checkHasBasicUserInfo()) throw new Error('User is not logged in')
      this.$patch({ ...user.getData(), site: '' })
    },
    applyScope(scope: { global_admin?: boolean; site_ids?: number[]; site_names?: string[] }) {
      const siteNames = scope.site_names ?? []
      this.$patch({
        global_admin: scope.global_admin ?? siteNames.length === 0,
        site_ids: scope.site_ids ?? [],
        site_names: siteNames,
      })
      if (this.is_admin && siteNames.length > 0 && !siteNames.includes(this.site)) {
        this.site = siteNames[0]
      }
    },
  },
  getters: {
    avatar: (state) => getGravatar(state.email),
    isGlobalAdmin: (state): boolean =>
      state.is_admin &&
      state.global_admin !== false &&
      !(Array.isArray(state.site_names) && state.site_names.length > 0),
  },
})

function getGravatar(email: string) {
  // TODO get avatar url from backend api
  const conf = getArtalk()?.ctx.conf?.gravatar
  if (!conf) return ''

  const emailHash =
    typeof conf.params == 'string' && conf.params.includes('sha256=1')
      ? sha256(email.toLowerCase()).toString()
      : md5(email.toLowerCase()).toString()

  return `${conf.mirror.replace(/\/$/, '')}/${emailHash}?${conf.params.replace(/^\?/, '')}`
}
