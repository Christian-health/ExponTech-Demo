// Package httputil 提供统一的 JSON 响应与错误封装。
package httputil

import (
	"encoding/json"
	"net/http"
)

// JSON 以统一编码写出 JSON 响应。
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Error 写出统一的错误结构 {"code": ..., "message": ...}。
func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]string{"code": code, "message": message})
}
