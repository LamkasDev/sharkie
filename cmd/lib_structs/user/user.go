package user

type UserId int32

const (
	UserIdInvalid = UserId(-1)
)

type UserColor uint32

const (
	UserColorBlue  = UserColor(0)
	UserColorRed   = UserColor(1)
	UserColorGreen = UserColor(2)
	UserColorPink  = UserColor(3)
)

type User struct {
	UserId      UserId
	UserName    string
	UserColor   UserColor
	PlayerIndex uint8
	LoggedIn    bool
}

// FirstUserId is player 1's user ID; player N gets FirstUserId+N-1.
const FirstUserId = UserId(1000)

// NewSlotUser returns the user of a player slot (0-based), logged out.
func NewSlotUser(slot int, name string) *User {
	return &User{
		UserId:      FirstUserId + UserId(slot),
		UserName:    name,
		UserColor:   UserColor(slot % 4),
		PlayerIndex: uint8(slot + 1),
	}
}

// Slot returns the user's player slot (0-based).
func (user *User) Slot() int {
	return int(user.PlayerIndex) - 1
}

const MaxLoginUsers = 4

type LoginUserIdList struct {
	UserIds [MaxLoginUsers]UserId
}
