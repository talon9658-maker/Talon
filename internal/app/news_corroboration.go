package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"talon/internal/storage"
)

func registerNewsCorroboration(mux *http.ServeMux, store *storage.Store) {
	mux.HandleFunc("POST /api/v1/news-events/{id}/corroboration", func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.RawQuery != "" {
			apiError(writer, 400, "invalid_corroboration", "只能核验当前报道版本")
			return
		}
		event, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || event <= 0 {
			apiError(writer, 400, "invalid_news_event", "新闻事件标识无效")
			return
		}
		var payload struct {
			Revision string `json:"revision_id"`
			Compared string `json:"compared_revision_id"`
			Review   string `json:"review_id"`
			Verdict  string `json:"verdict"`
			Note     string `json:"note"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || decoder.Decode(new(any)) != io.EOF {
			apiError(writer, 400, "invalid_corroboration", "核验格式无效")
			return
		}
		revision, revisionErr := strconv.ParseInt(payload.Revision, 10, 64)
		compared, comparedErr := strconv.ParseInt(payload.Compared, 10, 64)
		var prior int64
		if payload.Review != "" {
			prior, err = strconv.ParseInt(payload.Review, 10, 64)
		}
		if revisionErr != nil || comparedErr != nil || err != nil || revision <= 0 || compared <= 0 || prior < 0 {
			apiError(writer, 422, "invalid_corroboration", "请提供有效的两篇报道版本及核验版本")
			return
		}
		input := storage.NewsCorroborationInput{EventID: event, RevisionID: revision, ComparedID: compared, ExpectedReviewID: prior, Verdict: payload.Verdict, Note: payload.Note}
		result, err := store.ReviewNewsCorroboration(request.Context(), input, time.Now().UnixMilli())
		switch {
		case errors.Is(err, storage.ErrNotFound):
			apiError(writer, 404, "news_reference_not_found", "事件或对照报道版本不存在")
		case errors.Is(err, storage.ErrConflict):
			apiError(writer, 409, "corroboration_conflict", "报道或核验已变更，请刷新后重新核验")
		case errors.Is(err, storage.ErrNewsNotIndependent):
			apiError(writer, 422, "news_not_independent", "两篇报道不满足独立来源条件：需为不同已准入机构的原站报道、不同稿件，且发布时间相距不超过 36 小时")
		case errors.Is(err, storage.ErrInvalidNewsCorroboration):
			apiError(writer, 422, "invalid_corroboration", "请选择结论、对照版本并填写核验依据（最多 480 字节）")
		case err != nil:
			apiError(writer, 500, "corroboration_write_failed", "保存来源核验失败")
		default:
			writeJSON(writer, 201, map[string]any{"data": result})
		}
	})
}
