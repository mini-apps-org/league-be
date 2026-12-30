package matches

import (
	"reflect"
	"testing"

	"github.com/nguyentanvinh/league-be/internal/common"
)

// SubmitPlayerMatchResult copies the request body into PlayerMatchResult by field name, so a
// field renamed on one side would silently arrive as zero.
func TestSubmitPlayerMatchResultRequestCopiesEveryField(t *testing.T) {
	body := SubmitPlayerMatchResultRequest{HomeGames: 1, AwayGames: 2, TotalInnings: 3, HomeInnings: 6, AwayInnings: 7, HomeDefShots: 4, AwayDefShots: 5, HomeTimeouts: 8, AwayTimeouts: 9}

	got := common.CopyFieldsByName[PlayerMatchResult](&body)

	want := PlayerMatchResult{HomeGames: 1, AwayGames: 2, TotalInnings: 3, HomeInnings: 6, AwayInnings: 7, HomeDefShots: 4, AwayDefShots: 5, HomeTimeouts: 8, AwayTimeouts: 9}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("copied %+v, want %+v", got, want)
	}
}
