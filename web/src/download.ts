export async function download<T>(
  url: string,
  options?: RequestInit,
): Promise<T> {
  const response = await fetch(url, options);
  return {
    data: response.ok ? await response.blob() : await response.json(),
    status: response.status,
    headers: response.headers,
  } as T;
}
