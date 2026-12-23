package httpapi

import "github.com/danielgtaylor/huma/v2"

func accessOf(item *huma.PathItem, method string) string {
	op := map[string]*huma.Operation{"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete}[method]
	if op == nil {
		return ""
	}
	access, _ := op.Metadata["access"].(string)
	return access
}
