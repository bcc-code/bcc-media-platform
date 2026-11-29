package graph

import (
	"reflect"

	"github.com/bcc-code/bcc-media-platform/backend/utils"
)

// newPagination builds a generated *XPagination model from a page and its converted items.
// Every generated pagination model has the same paging fields; pagination_test.go checks that.
func newPagination[P any, T any, I any](page utils.PaginationResult[T], items I) *P {
	var p P
	v := reflect.ValueOf(&p).Elem()
	v.FieldByName("Total").SetInt(int64(page.Total))
	v.FieldByName("First").SetInt(int64(page.First))
	v.FieldByName("Offset").SetInt(int64(page.Offset))
	v.FieldByName("Cursor").SetString(page.Cursor.Encode())
	v.FieldByName("NextCursor").SetString(page.NextCursor.Encode())
	v.FieldByName("HasNext").SetBool(page.HasNext)
	v.FieldByName("HasPrevious").SetBool(page.HasPrevious)
	v.FieldByName("Items").Set(reflect.ValueOf(items))
	return &p
}
