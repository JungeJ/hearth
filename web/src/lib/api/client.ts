// Typed API client (openapi-fetch over the generated schema) bound to the app's auth session.
import createClient from 'openapi-fetch';
import type { paths } from './schema';
import { API_BASE, AuthSession } from './auth';
import { idbDel, idbGet, idbSet } from '../storage/idb';

export const session = new AuthSession({ get: idbGet, set: idbSet, del: idbDel });

export const api = createClient<paths>({
	baseUrl: API_BASE,
	fetch: (req: Request) => session.authFetch(req)
});
