// GDPR scrub of app users and the list of blocked ids. Superuser only.
import { useClientHandle, useMutation, useQuery } from '@urql/vue'
import type { MaybeRefOrGetter } from 'vue'
import { graphql } from '~/api'

export const blockedUsersPageSize = 50

const FindGdprUserDocument = graphql(`
  query FindGdprUser($query: String!) {
    gdpr {
      findUser(query: $query) {
        id
        blocked
      }
    }
  }
`)

const IsGdprBlockedDocument = graphql(`
  query IsGdprBlocked($id: ID!) {
    gdpr {
      isBlocked(id: $id)
    }
  }
`)

const GetBlockedUsersDocument = graphql(`
  query GetBlockedUsers($first: Int, $offset: Int) {
    gdpr {
      blockedUsers(first: $first, offset: $offset) {
        total
        items {
          id
          note
          blockedBy
          blockedAt
        }
      }
    }
  }
`)

const ScrubUserDocument = graphql(`
  mutation ScrubUser($id: ID!, $note: String) {
    gdpr {
      scrubUser(id: $id, note: $note) {
        deletedRows
        profilesDeleted
      }
    }
  }
`)

const UnblockUserDocument = graphql(`
  mutation UnblockUser($blockedUserId: ID!) {
    gdpr {
      unblockUser(blockedUserId: $blockedUserId)
    }
  }
`)

const blockedContext = { additionalTypenames: ['BlockedUser'] }

export function useBlockedUsers(page: MaybeRefOrGetter<number>) {
  const result = useQuery({
    query: GetBlockedUsersDocument,
    variables: computed(() => ({
      first: blockedUsersPageSize,
      offset: toValue(page) * blockedUsersPageSize
    })),
    context: blockedContext,
    requestPolicy: 'cache-and-network'
  })
  return {
    blockedUsers: computed(
      () => result.data.value?.gdpr.blockedUsers.items ?? []
    ),
    total: computed(() => result.data.value?.gdpr.blockedUsers.total ?? 0),
    fetching: result.fetching,
    error: result.error,
    refetch: () => result.executeQuery({ requestPolicy: 'network-only' })
  }
}

export function useGdpr() {
  const client = useClientHandle().client
  const scrub = useMutation(ScrubUserDocument)
  const unblock = useMutation(UnblockUserDocument)

  return {
    async findUser(query: string) {
      const res = await client
        .query(
          FindGdprUserDocument,
          { query },
          { requestPolicy: 'network-only' }
        )
        .toPromise()
      return { users: res.data?.gdpr.findUser ?? [], error: res.error }
    },
    async isBlocked(id: string) {
      const res = await client
        .query(IsGdprBlockedDocument, { id }, { requestPolicy: 'network-only' })
        .toPromise()
      return { blocked: res.data?.gdpr.isBlocked ?? false, error: res.error }
    },
    async scrubUser(id: string, note: string) {
      const res = await scrub.executeMutation(
        { id, note: note.trim() || null },
        blockedContext
      )
      return { result: res.data?.gdpr.scrubUser, error: res.error }
    },
    async unblockUser(blockedUserId: string) {
      const res = await unblock.executeMutation(
        { blockedUserId },
        blockedContext
      )
      return { error: res.error }
    }
  }
}
