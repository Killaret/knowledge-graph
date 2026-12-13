package tasks

func mergeTaskHeaders(headerMaps ...map[string]string) map[string]string {
	var out map[string]string
	for _, headers := range headerMaps {
		for key, value := range headers {
			if out == nil {
				out = make(map[string]string, len(headers))
			}
			out[key] = value
		}
	}
	return out
}
