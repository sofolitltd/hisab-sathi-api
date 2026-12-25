package datasync

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"hisab-sathi-api/internal/auth"
)

const (
	// photoBudget এক উত্তরে মোট ছবির মাপ — ধীর নেটেও যেন সময়মতো নামে।
	photoBudget = 1500 << 10
	// maxPhotoUIDs একবারে কতগুলো কাস্টমারের ছবি চাওয়া যায়।
	maxPhotoUIDs = 100
)

type photoDTO struct {
	UID   string `json:"uid"`
	Hash  string `json:"hash"`
	Photo string `json:"photo"`
}

// photos: চাওয়া কাস্টমারদের ছবি দেয়, [photoBudget] পর্যন্ত (অন্তত একটা)।
// `done`-এ যে uid-গুলো দেখা শেষ; বাকিগুলো অ্যাপ আবার চায়। `done`-এ আছে কিন্তু
// `photos`-এ নেই মানে সার্ভারে ওই ছবি নেই।
func (h *Handler) photos(c *gin.Context) {
	var in struct {
		UIDs []string `json:"uids"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.UIDs) > maxPhotoUIDs {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ভুল অনুরোধ"})
		return
	}
	user := auth.UserID(c)
	out, done, size := []photoDTO{}, []string{}, 0
	for _, uid := range in.UIDs {
		rows, err := h.db.Query(c, `
			SELECT uid, md5(photo), photo FROM customers
			WHERE user_id = $1 AND uid = $2 AND photo <> ''`, user, uid)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "সার্ভারে সমস্যা"})
			return
		}
		var p photoDTO
		found := rows.Next()
		if found {
			err = rows.Scan(&p.UID, &p.Hash, &p.Photo)
		}
		rows.Close()
		if err == nil {
			err = rows.Err()
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "সার্ভারে সমস্যা"})
			return
		}
		if found {
			if len(out) > 0 && size+len(p.Photo) > photoBudget {
				break
			}
			size += len(p.Photo)
			out = append(out, p)
		}
		done = append(done, uid)
	}
	c.JSON(http.StatusOK, gin.H{"photos": out, "done": done})
}
