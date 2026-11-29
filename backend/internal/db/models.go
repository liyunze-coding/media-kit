package db

type Platform struct {
	Name      string `json:"name"`
	Handle    string `json:"handle"`
	URL       string `json:"url"`
	Followers int64  `json:"followers"`
}

type MonthlyViews struct {
	Platform string `json:"platform"`
	Views    int64  `json:"views"`
}

type CollabInput struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	URL   string `json:"url"`
}

type Collab struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	URL   string `json:"url"`
}

type TwitchLocationInput struct {
	Country string  `json:"country"`
	Percent float64 `json:"percent"`
}

type TwitchLocation struct {
	ID      int64   `json:"id"`
	Country string  `json:"country"`
	Percent float64 `json:"percent"`
}

type AudienceGenderInput struct {
	Gender  string  `json:"gender"`
	Percent float64 `json:"percent"`
	Color   *string `json:"color"`
}

type AudienceGender struct {
	ID      int64   `json:"id"`
	Gender  string  `json:"gender"`
	Percent float64 `json:"percent"`
	Color   *string `json:"color"`
}

type AudienceAgeGenderInput struct {
	AgeRange string  `json:"age_range"`
	Gender   string  `json:"gender"`
	Percent  float64 `json:"percent"`
}

type AudienceAgeGender struct {
	ID       int64   `json:"id"`
	AgeRange string  `json:"age_range"`
	Gender   string  `json:"gender"`
	Percent  float64 `json:"percent"`
}
