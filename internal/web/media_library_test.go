package web_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestMediaDuplicateAndMetadataHTTP(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	var img bytes.Buffer
	if e := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 3, 3))); e != nil {
		t.Fatal(e)
	}
	upload := func(copy bool) *httptest.ResponseRecorder {
		t.Helper()
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		mw.WriteField("csrf", csrf)
		if copy {
			mw.WriteField("copy", "1")
		}
		f, _ := mw.CreateFormFile("file", "picture.png")
		f.Write(img.Bytes())
		mw.Close()
		r := httptest.NewRequest("POST", c.cfg.BaseURL+"/admin/media", &b)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Origin", c.cfg.BaseURL)
		r.Header.Set("Accept", "application/json")
		for _, cookie := range c.cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		return w
	}
	first := upload(false)
	c.expect(first, 200)
	var result map[string]string
	if e := json.Unmarshal(first.Body.Bytes(), &result); e != nil {
		t.Fatal(e)
	}
	id := result["id"]
	duplicate := upload(false)
	c.expect(duplicate, 409)
	var payload struct {
		Duplicate struct {
			ID string `json:"id"`
		} `json:"duplicate"`
	}
	if e := json.Unmarshal(duplicate.Body.Bytes(), &payload); e != nil || payload.Duplicate.ID != id {
		t.Fatal(duplicate.Body.String(), e)
	}
	c.expect(upload(true), 200)
	form := url.Values{"csrf": {csrf}, "display_name": {"私人名称"}, "description": {"隐私备注"}}
	c.expect(c.request("POST", "/admin/media/"+id+"/metadata", form, true), 303)
	c.expect(c.request("GET", "/admin/media?q="+url.QueryEscape("隐私备注"), nil, false), 200)
	c.expect(c.request("POST", "/admin/media/"+id+"/metadata", form, false), 403)
}

func TestCollectionInvalidRename(t *testing.T) {
	c := setup(t)
	c.expect(c.request("GET", "/admin/collections?format=json", nil, false), 303)
	csrf := c.login()
	for _, id := range []string{"bad", "0", "-1", "999999999999999999999999"} {
		c.expect(c.request("POST", "/admin/collections", url.Values{"csrf": {csrf}, "id": {id}, "name": {"Unexpected"}}, true), 400)
	}
	list, e := c.s.Collections()
	if e != nil || len(list) != 0 {
		t.Fatal(list, e)
	}
}
